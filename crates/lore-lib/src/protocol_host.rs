//! Lore protocol host — owns the lifecycle of the Lore gRPC and QUIC servers.
//!
//! This module provides [`LoreProtocolHost`], which starts and stops the Lore
//! protocol servers (gRPC + QUIC) inside the same process. It does NOT call
//! `server_main()` or any CLI/telemetry initialization — it builds the servers
//! directly using the lore-server public builder types.

use std::collections::HashMap;
use std::net::SocketAddr;
use std::sync::Arc;
use std::time::Duration;

use lore_base::runtime::LORE_CONTEXT;
use lore_revision::environment::EnvironmentConfig;
use lore_server::auth::jwt::JwtVerifier;
use lore_server::grpc::server::FeatureSettings;
use lore_server::grpc::GrpcServerBuilder;
use lore_server::hooks::HookDispatcher;
use lore_server::notification::local::NotificationSender;
use lore_server::protocol::attribute_map::AttributeMap;
use lore_server::quic::quinn::service_store::ServiceStore;
use lore_server::quic::quinn::service_store::StreamDataHandlerBuilder;
use lore_server::quic::replication_store_service::server::ReplicationStoreService;
use lore_server::quic::storage_service::StorageService;
use lore_server::quic::storage_service_v4::StorageServiceV4;
use lore_server::quic::stream_handler::StreamHandler;
use lore_server::quic::StreamHandlerFactory;
use lore_server::quic::quinn::{QuinnConfigBuilder, QuinnServer};
use lore_server::util::setup_execution;
use lore_storage::{ImmutableStore, MutableStore};
use tokio::sync::watch;
use tracing::{error, info};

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

impl LoreProtocolHost {
    /// Start the Lore protocol servers (gRPC + QUIC) on the given address.
    ///
    /// # Arguments
    ///
    /// * `immutable` — The shared immutable store (also used as the local store).
    /// * `mutable` — The shared mutable store.
    /// * `addr` — The socket address to bind both servers to.
    pub async fn start(
        immutable: Arc<dyn ImmutableStore>,
        mutable: Arc<dyn MutableStore>,
        addr: SocketAddr,
    ) -> Result<Self, Box<dyn std::error::Error>> {
        lore_storage::assume_server_policies();
        lore_transport::grpc::set_user_agent(
            "sourcelab-lore/0.1.0".to_string(),
        );

        let execution = setup_execution(
            "sourcelab-lore",
            String::default(),
            String::default(),
        );

        // Acquire the stores before entering LORE_CONTEXT scope.
        // These live across the LORE_CONTEXT scope by Arc reference.
        LORE_CONTEXT
            .scope(execution, async move {
                // --- gRPC server via GrpcServerBuilder ---
                let environment = EnvironmentConfig::default();
                let feature = FeatureSettings::default();
                let (shutdown_tx, mut shutdown_rx) = watch::channel(());

        let grpc_server = GrpcServerBuilder::new()
                        .with_environment(environment)
                        .with_feature(feature)
                        .with_immutable_store(immutable.clone(), immutable.clone())
                        .with_mutable_store(mutable.clone())
                        .with_lock_store(None)
                        .with_notification(
                            Arc::new(NotificationSender::default()),
                            None,
                        )
                        .with_hook_dispatcher(Arc::new(HookDispatcher::empty()))
                        .with_tls_config(None, None, None)?
                        .with_admin_endpoints(HashMap::new(), Vec::new())
                        .with_http2_config(
                            None,
                            None,
                            Duration::from_secs(50),
                            None,
                            Default::default(),
                            None,
                        )
                        .with_jwt_verifier(None)?
                        .serve(addr, async move {
                            shutdown_rx.changed().await.ok();
                        });

                // Spawn gRPC onto the Lore runtime so lore_spawn!
                // (used internally by the server) propagates LORE_CONTEXT.
                let grpc_handle = lore_base::runtime::runtime().spawn(
                    LORE_CONTEXT.scope(
                        setup_execution(
                            "sourcelab-grpc",
                            String::default(),
                            String::default(),
                        ),
                        async move {
                            if let Err(e) = grpc_server.await {
                                error!("gRPC server error: {e}");
                            }
                        },
                    ),
                );

                // --- QUIC server ---
                // Generate an ephemeral self-signed certificate.
                let cert = lore_transport::tls::generate_self_signed(
                    vec!["sourcelab.local".to_string()],
                )?;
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

    /// Gracefully shut down both servers.
    ///
    /// Signals the gRPC server via the watch channel, closes the QUIC endpoint,
    /// and waits for the gRPC server task to complete.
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
///
/// Registers the standard Lore QUIC protocol handlers (v0 storage, v4 storage,
/// and replication) using the shared stores, mirroring the setup that
/// `lore-server`'s `QuicPublicStreamHandler` would perform.
struct SourceLabQuicHandler {
    service_store: ServiceStore,
}

impl SourceLabQuicHandler {
    /// Create a new handler factory with handlers wired to the given stores.
    fn new(
        immutable_store: Arc<dyn ImmutableStore>,
        mutable_store: Arc<dyn MutableStore>,
    ) -> Self {
        let mut service_store = ServiceStore::default();

        // Register v0 storage protocol ("urc/0.2")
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
                    Box::new(StreamHandler::new(
                        Arc::new(service),
                        context,
                        100,
                        None,
                    ))
                }),
            );
        }

        // Register v4 storage protocol ("lore-storage/0.4")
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
                    Box::new(StreamHandler::new(
                        Arc::new(service),
                        context,
                        100,
                        None,
                    ))
                }),
            );
        }

        // Register replication protocol ("urc/rs-1.0")
        {
            let immutable = immutable_store.clone();
            service_store.add_service(
                "urc/rs-1.0",
                Box::new(move |context: Arc<AttributeMap>| {
                    let service = ReplicationStoreService::new(
                        immutable.clone(),
                        immutable.clone(),
                    );
                    Box::new(StreamHandler::new(
                        Arc::new(service),
                        context,
                        100,
                        None,
                    ))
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
