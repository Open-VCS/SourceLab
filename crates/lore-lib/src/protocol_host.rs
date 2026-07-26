//! Lore protocol host — owns the lifecycle of the Lore gRPC and QUIC servers.
//!
//! This module provides [`LoreProtocolHost`], which starts and stops the Lore
//! protocol servers (gRPC + QUIC) inside the same process. It does NOT call
//! `server_main()` or any CLI/telemetry initialization — it builds the servers
//! directly using the lore-server public builder types.

use std::collections::HashMap;
use std::net::SocketAddr;
use std::pin::Pin;
use std::sync::Arc;
use std::task::{Context, Poll};
use std::time::Duration;

use async_trait::async_trait;
use jsonwebtoken::{Algorithm, DecodingKey};
use lore_base::runtime::LORE_CONTEXT;
use lore_base::types::Context as LoreContext;
use lore_revision::environment::EnvironmentConfig;
use lore_server::auth::jwk::{JWKService, JWKServiceError};
use lore_server::auth::jwt::JwtVerifier;
use lore_server::grpc::GrpcServerBuilder;
use lore_server::grpc::server::FeatureSettings;
use lore_server::hooks::HookDispatcher;
use lore_server::notification::local::NotificationSender;
use lore_server::protocol::attribute_map::AttributeMap;
use lore_server::quic::StreamHandlerFactory;
use lore_server::quic::quinn::service_store::ServiceStore;
use lore_server::quic::quinn::service_store::StreamDataHandlerBuilder;
use lore_server::quic::quinn::{QuinnConfigBuilder, QuinnServer};
use lore_server::quic::replication_store_service::server::ReplicationStoreService;
use lore_server::quic::storage_service::StorageService;
use lore_server::quic::storage_service_v4::StorageServiceV4;
use lore_server::quic::stream_handler::StreamHandler;
use lore_server::util::setup_execution;
use lore_storage::{ImmutableStore, MutableStore};
use tokio::sync::watch;
use tonic::body::Body;
use tonic::metadata::MetadataMap;
use tower::{Layer, Service};
use tracing::{error, info};

/// The HTTP body type used internally by tonic's gRPC router.
type GrpcBody = Body;

/// Manages the lifecycle of the Lore protocol servers (gRPC and QUIC).
///
/// Created via [`LoreProtocolHost::start`] and cleanly shut down via
/// [`LoreProtocolHost::shutdown`].
pub struct LoreProtocolHost {
    /// Handle to the spawned gRPC server task.
    grpc_handle: Option<tokio::task::JoinHandle<()>>,
    /// The running QUIC server.
    quinn_server: Option<QuinnServer>,
    /// Sender for the gRPC shutdown signal.
    shutdown_tx: Option<watch::Sender<()>>,
}

const SOURCELAB_JWT_KEY_ID: &str = "sourcelab";
const SOURCELAB_JWT_AUDIENCE: &str = "lore";
const SOURCELAB_JWT_ISSUER: &str = "sourcelab";

struct SourceLabJwkService {
    secret: Vec<u8>,
}

#[async_trait]
impl JWKService for SourceLabJwkService {
    async fn get_key(&self, key_id: &str) -> Result<(DecodingKey, Algorithm), JWKServiceError> {
        if key_id != SOURCELAB_JWT_KEY_ID {
            return Err(JWKServiceError::NotFound);
        }
        Ok((DecodingKey::from_secret(&self.secret), Algorithm::HS256))
    }
}

fn jwt_verifier(secret: Option<&str>) -> Option<JwtVerifier> {
    secret.map(|secret| JwtVerifier {
        jwk_service: Arc::new(SourceLabJwkService {
            secret: secret.as_bytes().to_vec(),
        }),
        jwt_issuer: Some(SOURCELAB_JWT_ISSUER.to_string()),
        jwt_audience: Some(vec![SOURCELAB_JWT_AUDIENCE.to_string()]),
    })
}

// ---------------------------------------------------------------------------
// SourceLab gRPC auth Tower layer
// ---------------------------------------------------------------------------

/// Determines whether a gRPC URI path is a write operation that requires auth.
fn is_write_rpc(path: &str) -> bool {
    let method = path.rsplit('/').next().unwrap_or("");
    method.starts_with("Create")
        || method.starts_with("Delete")
        || method.starts_with("Put")
        || method.starts_with("Update")
        || method.starts_with("Set")
        || method == "BranchPush"
        || method == "BranchCreate"
        || method == "BranchDelete"
        || method == "Obliterate"
}

/// Extract a Bearer token from gRPC request metadata.
fn extract_bearer_token(metadata: &MetadataMap) -> Option<String> {
    metadata
        .get("authorization")
        .and_then(|v| v.to_str().ok())
        .and_then(|v| {
            if v.starts_with("Bearer ") {
                Some(v[7..].to_string())
            } else {
                None
            }
        })
}

/// Extract the Lore repository ID from gRPC request metadata as a display string.
fn repo_id_from_metadata(metadata: &MetadataMap) -> Option<String> {
    use lore_transport::grpc::{PARTITION_ID_KEY, REPOSITORY_ID_KEY};

    let val = metadata
        .get_bin(PARTITION_ID_KEY)
        .or_else(|| metadata.get_bin(REPOSITORY_ID_KEY))?;
    let bytes = val.to_bytes().ok()?;
    let ctx: LoreContext = bytes.into();
    Some(ctx.to_string())
}

/// Tower layer that enforces SourceLab JWT auth + push-permission for write RPCs.
///
/// Read RPCs pass through without any auth check.
#[derive(Clone)]
pub struct SourceLabAuthLayer {
    jwt_verifier: Option<Arc<JwtVerifier>>,
    internal_api_key: String,
    internal_url: String,
}

impl SourceLabAuthLayer {
    pub fn new(
        jwt_verifier: Option<Arc<JwtVerifier>>,
        internal_api_key: String,
        internal_url: String,
    ) -> Self {
        Self {
            jwt_verifier,
            internal_api_key,
            internal_url,
        }
    }
}

impl<S> Layer<S> for SourceLabAuthLayer
where
    S: Service<http::Request<Body>, Response = http::Response<GrpcBody>> + Clone + Send + 'static,
    S::Future: Send + 'static,
    S::Error: Into<Box<dyn std::error::Error + Send + Sync + 'static>>,
{
    type Service = SourceLabAuthService<S>;

    fn layer(&self, inner: S) -> Self::Service {
        SourceLabAuthService {
            inner,
            jwt_verifier: self.jwt_verifier.clone(),
            internal_api_key: self.internal_api_key.clone(),
            internal_url: self.internal_url.clone(),
        }
    }
}

/// Tower service that wraps a tonic gRPC handler and enforces auth for write RPCs.
#[derive(Clone)]
pub struct SourceLabAuthService<S> {
    inner: S,
    jwt_verifier: Option<Arc<JwtVerifier>>,
    internal_api_key: String,
    internal_url: String,
}

impl<S> SourceLabAuthService<S> {
    /// Test helper: construct directly without the Tower Layer wrapper.
    /// Only visible when compiling tests.
    #[doc(hidden)]
    pub fn new_for_test(
        inner: S,
        jwt_secret: Option<&str>,
        internal_api_key: String,
        internal_url: String,
    ) -> Self {
        Self {
            inner,
            jwt_verifier: jwt_verifier(jwt_secret).map(Arc::new),
            internal_api_key,
            internal_url,
        }
    }
}

fn empty_grpc_body() -> GrpcBody {
    Body::empty()
}

fn error_response(status: tonic::Status) -> http::Response<GrpcBody> {
    let (parts, _): (http::response::Parts, ()) = status.into_http().into_parts();
    http::Response::from_parts(parts, empty_grpc_body())
}

impl<S> Service<http::Request<Body>> for SourceLabAuthService<S>
where
    S: Service<http::Request<Body>, Response = http::Response<GrpcBody>> + Clone + Send + 'static,
    S::Future: Send + 'static,
    S::Error: Into<Box<dyn std::error::Error + Send + Sync + 'static>>,
{
    type Response = http::Response<GrpcBody>;
    type Error = std::io::Error;
    type Future =
        Pin<Box<dyn std::future::Future<Output = Result<Self::Response, Self::Error>> + Send>>;

    fn poll_ready(&mut self, cx: &mut Context<'_>) -> Poll<Result<(), Self::Error>> {
        self.inner
            .poll_ready(cx)
            .map_err(|e| std::io::Error::other(e.into()))
    }

    fn call(&mut self, req: http::Request<Body>) -> Self::Future {
        let path = req.uri().path().to_string();

        // Read RPC or no JWT verifier configured -> pass through without auth
        if !is_write_rpc(&path) || self.jwt_verifier.is_none() {
            let mut inner = self.inner.clone();
            return Box::pin(async move {
                inner
                    .call(req)
                    .await
                    .map_err(|e| std::io::Error::other(e.into()))
            });
        }

        // Write RPC -- extract metadata via tonic::Request::from_http before consuming req
        let uri = req.uri().clone();
        let method = req.method().clone();
        let version = req.version();

        let grpc_req = tonic::Request::from_http(req);
        let (metadata, extensions, body) = grpc_req.into_parts();

        let token = match extract_bearer_token(&metadata) {
            Some(t) => t,
            None => {
                return Box::pin(async move {
                    Ok(error_response(tonic::Status::unauthenticated(
                        "missing authorization header",
                    )))
                });
            }
        };

        let repo_id_str = repo_id_from_metadata(&metadata);
        let verifier = self.jwt_verifier.as_ref().unwrap().clone();
        let internal_api_key = self.internal_api_key.clone();
        let internal_url = self.internal_url.clone();
        let mut inner = self.inner.clone();

        Box::pin(async move {
            // Reconstruct http request from tonic parts for the inner service
            let mut out_req = http::Request::new(body);
            *out_req.version_mut() = version;
            *out_req.method_mut() = method;
            *out_req.uri_mut() = uri;
            *out_req.headers_mut() = metadata.into_headers();
            *out_req.extensions_mut() = extensions;

            // 1. Verify JWT
            let auth_token = match verifier.verify_token(&token).await {
                Ok(t) => t,
                Err(_) => {
                    return Ok(error_response(tonic::Status::unauthenticated(
                        "invalid JWT",
                    )));
                }
            };

            // 2. Get repo ID for permission check
            let lore_repo_id = match repo_id_str {
                Some(id) => id,
                None => {
                    return Ok(error_response(tonic::Status::invalid_argument(
                        "missing repository ID",
                    )));
                }
            };

            // 3. Check push permission via internal HTTP endpoint
            let url = format!(
                "{}/api/v1/internal/repos/by-lore-id/{}/check-permission?permission=push",
                internal_url, lore_repo_id
            );

            let client = reqwest::ClientBuilder::new()
                .no_proxy()
                .build()
                .unwrap_or_default();
            let resp = client
                .get(&url)
                .header("X-Internal-Api-Key", &internal_api_key)
                .header("X-User-Id", &auth_token.user_id)
                .send()
                .await;

            match resp {
                Ok(r) if r.status().is_success() => match r.text().await {
                    Ok(body)
                        if serde_json::from_str::<serde_json::Value>(&body)
                            .ok()
                            .and_then(|value| {
                                value.get("allowed").and_then(|allowed| allowed.as_bool())
                            })
                            == Some(true) =>
                    {
                        inner
                            .call(out_req)
                            .await
                            .map_err(|e| std::io::Error::other(e.into()))
                    }
                    Ok(_) => Ok(error_response(tonic::Status::permission_denied(
                        "push permission denied",
                    ))),
                    Err(_) => Ok(error_response(tonic::Status::unavailable(
                        "invalid permission check response",
                    ))),
                },
                Ok(r) if r.status() == http::StatusCode::FORBIDDEN => Ok(error_response(
                    tonic::Status::permission_denied("push permission denied"),
                )),
                _ => Ok(error_response(tonic::Status::unavailable(
                    "permission check failed",
                ))),
            }
        })
    }
}

// ---------------------------------------------------------------------------
// LoreProtocolHost implementation
// ---------------------------------------------------------------------------

impl LoreProtocolHost {
    /// Start the Lore protocol servers (gRPC + QUIC) on the given address.
    pub async fn start(
        immutable: Arc<dyn ImmutableStore>,
        mutable: Arc<dyn MutableStore>,
        addr: SocketAddr,
        jwt_secret: Option<&str>,
        internal_api_key: Option<String>,
        internal_url: String,
    ) -> Result<Self, Box<dyn std::error::Error>> {
        lore_storage::assume_server_policies();
        lore_transport::grpc::set_user_agent("sourcelab-lore/0.1.0".to_string());

        let execution = setup_execution("sourcelab-lore", String::default(), String::default());

        LORE_CONTEXT
            .scope(execution, async move {
                let environment = EnvironmentConfig::default();
                let feature = FeatureSettings::default();
                let (shutdown_tx, shutdown_rx) = watch::channel(());

                let auth_layer = SourceLabAuthLayer::new(
                    jwt_verifier(jwt_secret).map(Arc::new),
                    internal_api_key.clone().unwrap_or_default(),
                    internal_url,
                );

                let grpc_immutable = immutable.clone();
                let grpc_mutable = mutable.clone();
                let grpc_handle = lore_base::runtime::runtime().spawn(LORE_CONTEXT.scope(
                    setup_execution("sourcelab-grpc", String::default(), String::default()),
                    async move {
                        if let Err(e) = GrpcServerBuilder::new()
                            .with_environment(environment)
                            .with_feature(feature)
                            .with_immutable_store(grpc_immutable.clone(), grpc_immutable.clone())
                            .with_mutable_store(grpc_mutable.clone())
                            .with_lock_store(None)
                            .with_notification(Arc::new(NotificationSender::default()), None)
                            .with_hook_dispatcher(Arc::new(HookDispatcher::empty()))
                            .with_tls_config(None, None, None)
                            .unwrap()
                            .with_admin_endpoints(HashMap::new(), Vec::new())
                            .with_http2_config(
                                None,
                                None,
                                Duration::from_secs(50),
                                None,
                                Default::default(),
                                None,
                            )
                            .serve_with_layer(
                                addr,
                                async move {
                                    let mut rx = shutdown_rx;
                                    rx.changed().await.ok();
                                },
                                None,
                                auth_layer,
                            )
                            .await
                        {
                            error!("gRPC server error: {e}");
                        }
                    },
                ));

                // --- QUIC server ---
                let cert =
                    lore_transport::tls::generate_self_signed(vec!["sourcelab.local".to_string()])?;
                let cert_dir = std::env::temp_dir().join("sourcelab-lore");
                std::fs::create_dir_all(&cert_dir)?;
                let cert_file = cert_dir.join("quic-cert.pem");
                let key_file = cert_dir.join("quic-key.pem");
                std::fs::write(&cert_file, &cert.cert_pem)?;
                std::fs::write(&key_file, &cert.key_pem)?;

                let factory = SourceLabQuicHandler::new(immutable.clone(), mutable.clone());
                let quinn_config = QuinnConfigBuilder::default()
                    .server_metrics_name("sourcelab-lore")
                    .address(addr)
                    .cert_file(cert_file)
                    .pkey_file(key_file)
                    .stream_handler_factory(Box::new(factory))
                    .build()?;

                let quinn_server = QuinnServer::start(quinn_config)?;

                info!("Lore protocol server started on {addr}");

                Ok::<_, Box<dyn std::error::Error>>(Self {
                    grpc_handle: Some(grpc_handle),
                    quinn_server: Some(quinn_server),
                    shutdown_tx: Some(shutdown_tx),
                })
            })
            .await
    }

    pub async fn shutdown(&mut self) {
        if let Some(tx) = self.shutdown_tx.take() {
            let _ = tx.send(());
        }
        if let Some(server) = self.quinn_server.take() {
            server.close().await;
        }
        if let Some(handle) = self.grpc_handle.take() {
            let _ = handle.await;
        }
    }
}

/// A QUIC stream handler factory for SourceLab's Lore protocol host.
struct SourceLabQuicHandler {
    service_store: ServiceStore,
}

impl SourceLabQuicHandler {
    fn new(immutable_store: Arc<dyn ImmutableStore>, mutable_store: Arc<dyn MutableStore>) -> Self {
        let mut service_store = ServiceStore::default();

        {
            let immutable = immutable_store.clone();
            let mutable = mutable_store.clone();
            service_store.add_service(
                "urc/0.2",
                Box::new(move |context: Arc<AttributeMap>| {
                    let service = StorageService::new(
                        Arc::new(None::<JwtVerifier>),
                        immutable.clone(),
                        immutable.clone(),
                        mutable.clone(),
                    );
                    Box::new(StreamHandler::new(Arc::new(service), context, 100, None))
                }),
            );
        }

        {
            let immutable = immutable_store.clone();
            let mutable = mutable_store.clone();
            service_store.add_service(
                "lore-storage/0.4",
                Box::new(move |context: Arc<AttributeMap>| {
                    let service = StorageServiceV4::new(
                        Arc::new(None::<JwtVerifier>),
                        immutable.clone(),
                        immutable.clone(),
                        mutable.clone(),
                    );
                    Box::new(StreamHandler::new(Arc::new(service), context, 100, None))
                }),
            );
        }

        {
            let immutable = immutable_store.clone();
            service_store.add_service(
                "urc/rs-1.0",
                Box::new(move |context: Arc<AttributeMap>| {
                    let service =
                        ReplicationStoreService::new(immutable.clone(), immutable.clone());
                    Box::new(StreamHandler::new(Arc::new(service), context, 100, None))
                }),
            );
        }

        Self { service_store }
    }
}

impl StreamHandlerFactory for SourceLabQuicHandler {
    fn supported_protocols(&self) -> Vec<String> {
        self.service_store.get_supported_services()
    }

    fn get_stream_handler_builder(
        &self,
        protocol: &str,
    ) -> Option<(&&'static str, &StreamDataHandlerBuilder)> {
        self.service_store.get_stream_builder(protocol)
    }

    fn name(&self) -> &'static str {
        "SourceLabQuicHandler"
    }
}

#[cfg(test)]
mod tests {
    use std::convert::Infallible;
    use std::pin::Pin;
    use std::sync::Arc;
    use std::sync::atomic::{AtomicUsize, Ordering};
    use std::task::{Context, Poll};

    use http::Request;
    use http::Response;
    use http_body_util::BodyExt;
    use jsonwebtoken::{EncodingKey, Header, encode};
    use serde_json::{Value, json};
    use tower::Service;

    use super::{
        Algorithm, Body, GrpcBody, SOURCELAB_JWT_KEY_ID, SourceLabAuthService, empty_grpc_body,
        extract_bearer_token, is_write_rpc, jwt_verifier,
    };

    const SECRET: &str = "test-secret";

    fn source_lab_token(claims: Value, secret: &str) -> String {
        let mut header = Header::new(Algorithm::HS256);
        header.kid = Some(SOURCELAB_JWT_KEY_ID.to_string());
        encode(
            &header,
            &claims,
            &EncodingKey::from_secret(secret.as_bytes()),
        )
        .expect("test claims must encode")
    }

    fn claims() -> Value {
        json!({
            "sub": "user-1",
            "aud": "lore",
            "iss": "sourcelab",
            "iat": 1_700_000_000_u64,
            "exp": 4_102_444_800_u64,
            "env": "",
            "name": "alice",
            "preferred_username": "alice"
        })
    }

    fn test_empty_body() -> GrpcBody {
        empty_grpc_body()
    }

    #[derive(Clone)]
    struct MockService {
        call_count: Arc<AtomicUsize>,
    }

    impl Service<http::Request<Body>> for MockService {
        type Response = http::Response<GrpcBody>;
        type Error = Infallible;
        type Future =
            Pin<Box<dyn std::future::Future<Output = Result<Self::Response, Self::Error>> + Send>>;

        fn poll_ready(&mut self, _cx: &mut Context<'_>) -> Poll<Result<(), Self::Error>> {
            Poll::Ready(Ok(()))
        }

        fn call(&mut self, _req: http::Request<Body>) -> Self::Future {
            self.call_count.fetch_add(1, Ordering::SeqCst);
            Box::pin(async { Ok(Response::new(test_empty_body())) })
        }
    }

    #[test]
    fn absent_secret_keeps_protocol_auth_disabled() {
        assert!(jwt_verifier(None).is_none());
    }

    #[tokio::test]
    async fn verifier_accepts_sourcelab_issued_token() {
        let token = source_lab_token(claims(), SECRET);
        let verifier = jwt_verifier(Some(SECRET)).expect("secret enables verification");
        verifier
            .verify_token(&token)
            .await
            .expect("valid SourceLab token must verify");
    }

    #[tokio::test]
    async fn verifier_rejects_wrong_signature_audience_issuer_and_expiry() {
        let verifier = jwt_verifier(Some(SECRET)).expect("secret enables verification");
        assert!(
            verifier
                .verify_token(&source_lab_token(claims(), "other-secret"))
                .await
                .is_err()
        );
        let mut w = claims();
        w["aud"] = json!("other");
        assert!(
            verifier
                .verify_token(&source_lab_token(w, SECRET))
                .await
                .is_err()
        );
        let mut w = claims();
        w["iss"] = json!("other");
        assert!(
            verifier
                .verify_token(&source_lab_token(w, SECRET))
                .await
                .is_err()
        );
        let mut w = claims();
        w["exp"] = json!(0);
        assert!(
            verifier
                .verify_token(&source_lab_token(w, SECRET))
                .await
                .is_err()
        );
    }

    #[test]
    fn read_paths_are_not_write_rpcs() {
        assert!(!is_write_rpc("/lore.storage.v1.StorageService/GetObject"));
        assert!(!is_write_rpc(
            "/lore.revision.v1.RevisionService/GetRevision"
        ));
        assert!(!is_write_rpc(
            "/lore.repository.v1.RepositoryService/ListRepositories"
        ));
        assert!(!is_write_rpc(
            "/lore.environment.v1.EnvironmentService/GetEnvironment"
        ));
    }

    #[test]
    fn write_paths_are_write_rpcs() {
        assert!(is_write_rpc("/lore.storage.v1.StorageService/PutObject"));
        assert!(is_write_rpc(
            "/lore.revision.v1.RevisionService/CreateRevision"
        ));
        assert!(is_write_rpc(
            "/lore.repository.v1.RepositoryService/DeleteRepository"
        ));
        assert!(is_write_rpc("/lore.storage.v1.StorageService/BranchPush"));
        assert!(is_write_rpc("/urc.RevisionService/Obliterate"));
    }

    #[test]
    fn extract_bearer_token_missing() {
        assert_eq!(
            extract_bearer_token(&tonic::metadata::MetadataMap::new()),
            None
        );
    }

    #[test]
    fn extract_bearer_token_present() {
        let mut map = tonic::metadata::MetadataMap::new();
        map.insert("authorization", "Bearer my-token".parse().unwrap());
        assert_eq!(extract_bearer_token(&map), Some("my-token".to_string()));
    }

    #[tokio::test]
    async fn read_rpc_passes_through_without_auth() {
        let count = Arc::new(AtomicUsize::new(0));
        let mut svc = SourceLabAuthService {
            inner: MockService {
                call_count: count.clone(),
            },
            jwt_verifier: None,
            internal_api_key: String::new(),
            internal_url: String::new(),
        };
        let resp = svc
            .call(
                Request::builder()
                    .uri("/lore.storage.v1.StorageService/GetObject")
                    .body(Body::empty())
                    .unwrap(),
            )
            .await
            .unwrap();
        assert!(resp.status().is_success());
        assert_eq!(count.load(Ordering::SeqCst), 1);
    }

    #[tokio::test]
    async fn write_rpc_rejects_missing_token() {
        let count = Arc::new(AtomicUsize::new(0));
        let verifier = jwt_verifier(Some(SECRET)).map(Arc::new);
        let mut svc = SourceLabAuthService {
            inner: MockService {
                call_count: count.clone(),
            },
            jwt_verifier: verifier,
            internal_api_key: "key".to_string(),
            internal_url: "http://localhost:0".to_string(),
        };
        let resp = svc
            .call(
                Request::builder()
                    .uri("/lore.storage.v1.StorageService/PutObject")
                    .body(Body::empty())
                    .unwrap(),
            )
            .await
            .unwrap();
        // gRPC errors use HTTP 200 with a grpc-status header
        assert_eq!(resp.status(), http::StatusCode::OK);
        assert_eq!(
            resp.headers()
                .get("grpc-status")
                .and_then(|v| v.to_str().ok()),
            Some("16"), // UNAUTHENTICATED
        );
        assert_eq!(
            count.load(Ordering::SeqCst),
            0,
            "inner not called for write without token"
        );
    }

    #[tokio::test]
    async fn write_rpc_rejects_invalid_token() {
        let count = Arc::new(AtomicUsize::new(0));
        let verifier = jwt_verifier(Some(SECRET)).map(Arc::new);
        let mut svc = SourceLabAuthService {
            inner: MockService {
                call_count: count.clone(),
            },
            jwt_verifier: verifier,
            internal_api_key: "key".to_string(),
            internal_url: "http://localhost:0".to_string(),
        };
        // Passing a bad JWT via the authorization header
        let req = Request::builder()
            .uri("/lore.storage.v1.StorageService/PutObject")
            .header("authorization", "Bearer invalid-token")
            .body(Body::empty())
            .unwrap();
        let resp = svc.call(req).await.unwrap();
        // gRPC errors use HTTP 200 with a grpc-status header
        assert_eq!(resp.status(), http::StatusCode::OK);
        assert_eq!(
            resp.headers()
                .get("grpc-status")
                .and_then(|v| v.to_str().ok()),
            Some("16"), // UNAUTHENTICATED
        );
        assert_eq!(count.load(Ordering::SeqCst), 0);
    }

    #[tokio::test]
    async fn read_rpc_with_verifier_passes_through() {
        let count = Arc::new(AtomicUsize::new(0));
        let verifier = jwt_verifier(Some(SECRET)).map(Arc::new);
        let mut svc = SourceLabAuthService {
            inner: MockService {
                call_count: count.clone(),
            },
            jwt_verifier: verifier,
            internal_api_key: "key".to_string(),
            internal_url: "http://localhost:0".to_string(),
        };
        let resp = svc
            .call(
                Request::builder()
                    .uri("/lore.storage.v1.StorageService/GetObject")
                    .body(Body::empty())
                    .unwrap(),
            )
            .await
            .unwrap();
        assert!(resp.status().is_success());
        assert_eq!(
            count.load(Ordering::SeqCst),
            1,
            "read passes even with verifier"
        );
    }
}
