//! End-to-end auth layer verification with a mock HTTP permission server.
//!
//! Tests the full SourceLabAuthService chain:
//!   1. Read op without auth -> passes through
//!   2. Write op without JWT -> UNAUTHENTICATED
//!   3. Write op with invalid JWT -> UNAUTHENTICATED
//!   4. Write op with valid JWT + granted permission -> passes through
//!   5. Write op with valid JWT + denied permission -> PERMISSION_DENIED
//!   6. Write op with valid JWT + missing repo ID -> INVALID_ARGUMENT

use std::convert::Infallible;
use std::net::SocketAddr;
use std::pin::Pin;
use std::sync::Arc;
use std::sync::atomic::{AtomicUsize, Ordering};
use std::task::{Context, Poll};

use http::Request;
use http::Response;
use jsonwebtoken::{Algorithm, EncodingKey, Header, encode};
use tonic::body::Body;
use tower::Service;

use sourcelab_lore_lib::SourceLabAuthService;

const SECRET: &str = "test-e2e-secret-00000000000000";
const INT_KEY: &str = "e2e-internal-key-0000000000";

// ---------------------------------------------------------------------------
// Mock permission server
// ---------------------------------------------------------------------------

struct MockPermSrv {
    url: String,
    shutdown_tx: Option<tokio::sync::oneshot::Sender<()>>,
    call_count: Arc<AtomicUsize>,
}

impl MockPermSrv {
    async fn start(allowed: bool) -> Self {
        let call_count = Arc::new(AtomicUsize::new(0));
        let cc = call_count.clone();
        let addr: SocketAddr = "127.0.0.1:0".parse().unwrap();
        let listener = tokio::net::TcpListener::bind(addr).await.unwrap();
        let bound_addr = listener.local_addr().unwrap();
        let url = format!("http://{bound_addr}");
        let (tx, rx) = tokio::sync::oneshot::channel::<()>();

        tokio::spawn(async move {
            let rx = &mut Some(rx);
            loop {
                tokio::select! {
                    result = listener.accept() => {
                        let (stream, _) = result.unwrap();
                        let cc = cc.clone();
                        let allowed = allowed;
                        tokio::spawn(async move {
                            use tokio::io::AsyncReadExt;
                            let mut buf = [0u8; 4096];
                            let n = match stream.readable().await {
                                Ok(()) => stream.try_read(&mut buf).unwrap_or(0),
                                Err(_) => 0,
                            };
                            if n == 0 { return; }
                            cc.fetch_add(1, Ordering::SeqCst);
                            let raw = String::from_utf8_lossy(&buf[..n]);
                            if !raw.contains("check-permission") { return; }
                            let body = format!(
                                r#"{{"allowed":{}}}"#,
                                if allowed { "true" } else { "false" }
                            );
                            let resp = format!(
                                "HTTP/1.1 200 OK\r\ncontent-length: {}\r\ncontent-type: application/json\r\nconnection: close\r\n\r\n{}",
                                body.len(), body
                            );
                            let _ = stream.writable().await;
                            let _ = stream.try_write(resp.as_bytes());
                        });
                    }
                    _ = rx.as_mut().unwrap() => break,
                }
            }
        });
        Self {
            url,
            shutdown_tx: Some(tx),
            call_count,
        }
    }
    fn calls(&self) -> usize {
        self.call_count.load(Ordering::SeqCst)
    }
}
impl Drop for MockPermSrv {
    fn drop(&mut self) {
        if let Some(tx) = self.shutdown_tx.take() {
            let _ = tx.send(());
        }
    }
}

// ---------------------------------------------------------------------------
// Mock inner service
// ---------------------------------------------------------------------------

#[derive(Clone)]
struct MockInner {
    count: Arc<AtomicUsize>,
}

impl Service<http::Request<Body>> for MockInner {
    type Response = http::Response<Body>;
    type Error = Infallible;
    type Future =
        Pin<Box<dyn std::future::Future<Output = Result<Self::Response, Self::Error>> + Send>>;
    fn poll_ready(&mut self, _cx: &mut Context<'_>) -> Poll<Result<(), Self::Error>> {
        Poll::Ready(Ok(()))
    }
    fn call(&mut self, _req: http::Request<Body>) -> Self::Future {
        self.count.fetch_add(1, Ordering::SeqCst);
        Box::pin(async { Ok(Response::new(Body::empty())) })
    }
}

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

fn empty() -> Body {
    Body::empty()
}

fn jwt() -> String {
    let mut h = Header::new(Algorithm::HS256);
    h.kid = Some("sourcelab".to_string());
    encode(
        &h,
        &serde_json::json!({
            "sub": "00000000-0000-0000-0000-000000000001",
            "aud": "lore",
            "iss": "sourcelab",
            "iat": 1_700_000_000_u64,
            "exp": 4_102_444_800_u64,
            "env": "",
            "name": "qatest",
            "preferred_username": "qatest"
        }),
        &EncodingKey::from_secret(SECRET.as_bytes()),
    )
    .expect("jwt")
}

fn gstatus(resp: &http::Response<Body>) -> u32 {
    resp.headers()
        .get("grpc-status")
        .and_then(|v| v.to_str().ok())
        .and_then(|s| s.parse().ok())
        .unwrap_or(0)
}

fn b64(s: &str) -> String {
    use base64::Engine;
    base64::engine::general_purpose::STANDARD.encode(s.as_bytes())
}

fn make_svc(
    has_auth: bool,
    url: String,
    count: Arc<AtomicUsize>,
) -> SourceLabAuthService<MockInner> {
    SourceLabAuthService::new_for_test(
        MockInner { count },
        if has_auth { Some(SECRET) } else { None },
        None, // authorizer
        INT_KEY.into(),
        url,
    )
}

// ---------------------------------------------------------------------------
// Tests
// ---------------------------------------------------------------------------

#[tokio::test]
async fn t1_read_passthrough_no_auth() {
    let ps = MockPermSrv::start(true).await;
    let c = Arc::new(AtomicUsize::new(0));
    let mut svc = make_svc(false, ps.url.clone(), c.clone());
    let resp = svc
        .call(
            Request::builder()
                .uri("/lore.repository.v1.RepositoryService/ListRepositories")
                .body(empty())
                .unwrap(),
        )
        .await
        .unwrap();
    assert!(resp.status().is_success(), "read ok");
    assert_eq!(c.load(Ordering::SeqCst), 1, "inner called");
}

#[tokio::test]
async fn t2_write_rejected_no_token() {
    let ps = MockPermSrv::start(true).await;
    let c = Arc::new(AtomicUsize::new(0));
    let mut svc = make_svc(true, ps.url.clone(), c.clone());
    let resp = svc
        .call(
            Request::builder()
                .uri("/lore.storage.v1.StorageService/BranchPush")
                .body(empty())
                .unwrap(),
        )
        .await
        .unwrap();
    assert_eq!(gstatus(&resp), 16, "UNAUTHENTICATED");
    assert_eq!(c.load(Ordering::SeqCst), 0, "inner not called");
}

#[tokio::test]
async fn t3_write_rejected_bad_token() {
    let ps = MockPermSrv::start(true).await;
    let c = Arc::new(AtomicUsize::new(0));
    let mut svc = make_svc(true, ps.url.clone(), c.clone());
    let req = Request::builder()
        .uri("/lore.storage.v1.StorageService/PutObject")
        .header("authorization", "Bearer bad-token")
        .body(empty())
        .unwrap();
    let resp = svc.call(req).await.unwrap();
    assert_eq!(gstatus(&resp), 16, "UNAUTHENTICATED");
    assert_eq!(c.load(Ordering::SeqCst), 0, "inner not called");
}

#[tokio::test]
async fn t4_write_granted_permission() {
    let ps = MockPermSrv::start(true).await;
    let c = Arc::new(AtomicUsize::new(0));
    let mut svc = make_svc(true, ps.url.clone(), c.clone());
    let req = Request::builder()
        .uri("/lore.storage.v1.StorageService/BranchPush")
        .header("authorization", format!("Bearer {}", jwt()))
        .header("urc-repository-id-bin", &b64("test-repo"))
        .body(empty())
        .unwrap();
    let resp = svc.call(req).await.unwrap();
    assert_eq!(
        c.load(Ordering::SeqCst),
        1,
        "inner called (grpc-status={})",
        gstatus(&resp)
    );
    assert!(ps.calls() >= 1, "perm server queried");
}

#[tokio::test]
async fn t5_write_denied_permission() {
    let ps = MockPermSrv::start(false).await;
    let c = Arc::new(AtomicUsize::new(0));
    let mut svc = make_svc(true, ps.url.clone(), c.clone());
    let req = Request::builder()
        .uri("/lore.storage.v1.StorageService/BranchPush")
        .header("authorization", format!("Bearer {}", jwt()))
        .header("urc-repository-id-bin", &b64("test-repo"))
        .body(empty())
        .unwrap();
    let resp = svc.call(req).await.unwrap();
    assert_eq!(gstatus(&resp), 7, "PERMISSION_DENIED");
    assert_eq!(c.load(Ordering::SeqCst), 0, "inner not called");
    assert!(ps.calls() >= 1, "perm server queried");
}

#[tokio::test]
async fn t6_write_missing_repo_id() {
    let ps = MockPermSrv::start(true).await;
    let c = Arc::new(AtomicUsize::new(0));
    let mut svc = make_svc(true, ps.url.clone(), c.clone());
    let req = Request::builder()
        .uri("/lore.storage.v1.StorageService/BranchPush")
        .header("authorization", format!("Bearer {}", jwt()))
        .body(empty())
        .unwrap();
    let resp = svc.call(req).await.unwrap();
    assert_eq!(gstatus(&resp), 3, "INVALID_ARGUMENT");
    assert_eq!(c.load(Ordering::SeqCst), 0, "inner not called");
}
