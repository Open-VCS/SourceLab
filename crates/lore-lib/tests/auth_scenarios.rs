//! Protocol-level authorization scenario tests.
//!
//! Tests the `SourceLabAuthService` with a mock `LoreAuthorizer` to
//! verify repository access control for the four fundamental clone
//! scenarios:
//!
//! 1. Anonymous read of a public repo   → passes through
//! 2. Owner reads own private repo      → passes through
//! 3. User reads another's public repo  → passes through (anonymous read)
//! 4. User reads another's private repo → PERMISSION_DENIED
//!
//! All tests use the in-process Rust Library directly (no external Lore
//! binary).

use std::collections::HashMap;
use std::convert::Infallible;
use std::pin::Pin;
use std::sync::Arc;
use std::sync::Mutex;
use std::sync::atomic::{AtomicUsize, Ordering};
use std::task::{Context, Poll};

use http::Request;
use http::Response;
use uuid::Uuid;
use jsonwebtoken::{Algorithm, EncodingKey, Header, encode};
use tonic::body::Body;
use tower::Service;

use sourcelab_lore_lib::{Authorize, LoreAuthorizer, SourceLabAuthService};

// ---------------------------------------------------------------------------
// Constants
// ---------------------------------------------------------------------------

const JWT_SECRET: &str = "test-auth-scenario-secret-0000000";
const USER_ALICE: &str = "alice-00000000-0000-0000-0000-000000000001";
const USER_BOB: &str = "bob-00000000-0000-0000-0000-000000000002";
// Repo IDs in hex format (Context::to_string() uses hex::encode, no dashes).
// These match 32-char hex encoded [u8; 16] UUIDs.
const REPO_PUBLIC_ALICE: &str  = "aaaaaaaa0000000000000000000000a1";
const REPO_PRIVATE_ALICE: &str = "aaaaaaaa0000000000000000000000a2";
const REPO_PRIVATE_BOB: &str   = "bbbbbbbb0000000000000000000000b2";
// ---------------------------------------------------------------------------
// Mock authorizer — configurable scenario controller
// ---------------------------------------------------------------------------

struct ScenarioAuthorizer {
    /// Map: repo_id → is_public (anonymous read allowed)
    public_repos: Mutex<HashMap<String, bool>>,
    /// Map: (user_id, repo_id) → has read access
    read_perms: Mutex<HashMap<(String, String), bool>>,
    /// Map: (user_id, repo_id) → has write access
    write_perms: Mutex<HashMap<(String, String), bool>>,
}

impl ScenarioAuthorizer {
    fn new() -> Self {
        Self {
            public_repos: Mutex::new(HashMap::new()),
            read_perms: Mutex::new(HashMap::new()),
            write_perms: Mutex::new(HashMap::new()),
        }
    }

    /// Mark a repository as publicly readable.
    fn set_public(&self, repo_id: &str) {
        self.public_repos.lock().unwrap().insert(repo_id.to_string(), true);
    }

    /// Grant a user read access to a repo.
    fn grant_read(&self, user_id: &str, repo_id: &str) {
        self.read_perms
            .lock()
            .unwrap()
            .insert((user_id.to_string(), repo_id.to_string()), true);
    }

    /// Grant a user write access to a repo.
    fn grant_write(&self, user_id: &str, repo_id: &str) {
        self.write_perms
            .lock()
            .unwrap()
            .insert((user_id.to_string(), repo_id.to_string()), true);
    }

    /// Revoke a user's read access (e.g. for another user's private repo).
    fn deny_read(&self, user_id: &str, repo_id: &str) {
        self.read_perms
            .lock()
            .unwrap()
            .insert((user_id.to_string(), repo_id.to_string()), false);
    }

    /// Revoke a user's write access.
    fn deny_write(&self, user_id: &str, repo_id: &str) {
        self.write_perms
            .lock()
            .unwrap()
            .insert((user_id.to_string(), repo_id.to_string()), false);
    }
}

#[async_trait::async_trait]
impl LoreAuthorizer for ScenarioAuthorizer {
    async fn authorize_anonymous_read(&self, lore_repository_id: &str) -> Authorize {
        if self
            .public_repos
            .lock()
            .unwrap()
            .get(lore_repository_id)
            .copied()
            .unwrap_or(false)
        {
            Authorize::Allowed
        } else {
            Authorize::Denied
        }
    }

    async fn verify_token(&self, token: &str, _required_scope: &str) -> Result<String, String> {
        // Decode the JWT to extract the `sub` claim, which is the user ID.
        let parts: Vec<&str> = token.split('.').collect();
        if parts.len() != 3 {
            return Err("malformed JWT".to_string());
        }
        let payload = decode_base64url(parts[1]).map_err(|_| "invalid JWT payload".to_string())?;
        let claims: serde_json::Value =
            serde_json::from_slice(&payload).map_err(|_| "invalid JSON".to_string())?;
        let sub = claims
            .get("sub")
            .and_then(|v| v.as_str())
            .ok_or("missing sub".to_string())?;
        Ok(sub.to_string())
    }

    async fn authorize_read(&self, user_id: &str, lore_repository_id: &str) -> Authorize {
        let key = (user_id.to_string(), lore_repository_id.to_string());
        let allowed = self
            .read_perms
            .lock()
            .unwrap()
            .get(&key)
            .copied()
            .unwrap_or(false);
        if allowed {
            Authorize::Allowed
        } else {
            Authorize::Denied
        }
    }

    async fn authorize_write(&self, user_id: &str, lore_repository_id: &str) -> Authorize {
        let key = (user_id.to_string(), lore_repository_id.to_string());
        let allowed = self
            .write_perms
            .lock()
            .unwrap()
            .get(&key)
            .copied()
            .unwrap_or(false);
        if allowed {
            Authorize::Allowed
        } else {
            Authorize::Denied
        }
    }
}

// ---------------------------------------------------------------------------
// Mock inner service — records that it was called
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

/// Create a Lore JWT for the given user ID.
fn jwt_for(user_id: &str) -> String {
    let mut h = Header::new(Algorithm::HS256);
    h.kid = Some("sourcelab".to_string());
    encode(
        &h,
        &serde_json::json!({
            "sub": user_id,
            "aud": "lore",
            "iss": "sourcelab",
            "iat": 1_700_000_000_u64,
            "exp": 4_102_444_800_u64,
            "env": "",
            "name": user_id,
            "preferred_username": user_id,
        }),
        &EncodingKey::from_secret(JWT_SECRET.as_bytes()),
    )
    .expect("JWT encoding should succeed")
}

/// Extract the gRPC status code from a response.
fn grpc_status(resp: &http::Response<Body>) -> u32 {
    resp.headers()
        .get("grpc-status")
        .and_then(|v| v.to_str().ok())
        .and_then(|s| s.parse().ok())
        .unwrap_or(0)
}



fn decode_base64url(value: &str) -> Result<Vec<u8>, ()> {
    fn digit(byte: u8) -> Result<u8, ()> {
        match byte {
            b'A'..=b'Z' => Ok(byte - b'A'),
            b'a'..=b'z' => Ok(byte - b'a' + 26),
            b'0'..=b'9' => Ok(byte - b'0' + 52),
            b'-' => Ok(62),
            b'_' => Ok(63),
            _ => Err(()),
        }
    }
    let mut output = Vec::with_capacity(value.len() * 3 / 4);
    let mut buffer = 0_u32;
    let mut bits = 0_u8;
    for byte in value.bytes() {
        buffer = (buffer << 6) | u32::from(digit(byte)?);
        bits += 6;
        if bits >= 8 {
            bits -= 8;
            output.push((buffer >> bits) as u8);
        }
    }
    Ok(output)
}

/// Build the auth service under test.
fn make_service(
    authorizer: Arc<ScenarioAuthorizer>,
    inner_count: Arc<AtomicUsize>,
) -> SourceLabAuthService<MockInner> {
    SourceLabAuthService::new_for_test(
        MockInner { count: inner_count },
        Some(JWT_SECRET),
        Some(authorizer as Arc<dyn LoreAuthorizer>),
        "test-internal-key".into(),
        "http://localhost:0".into(),
    )
}

/// Build a gRPC read request with optional Bearer token and repository ID.
fn read_request(
    uri: &str,
    token: Option<&str>,
    repo_id: Option<&str>,
) -> http::Request<Body> {
    let mut builder = Request::builder().uri(uri);
    if let Some(token) = token {
        builder = builder.header("authorization", format!("Bearer {token}"));
    }
    if let Some(repo_id) = repo_id {
        builder = builder.header("urc-repository-id-bin", &repo_id_bin(repo_id));
    }
    builder.body(empty()).expect("request should build")
}

/// Build a gRPC write request with optional Bearer token and repository ID.
fn write_request(
    uri: &str,
    token: Option<&str>,
    repo_id: Option<&str>,
) -> http::Request<Body> {
    let mut builder = Request::builder().uri(uri);
    if let Some(token) = token {
        builder = builder.header("authorization", format!("Bearer {token}"));
    }
    if let Some(repo_id) = repo_id {
        builder = builder.header("urc-repository-id-bin", &repo_id_bin(repo_id));
    }
    builder.body(empty()).expect("request should build")
}

/// Encode a UUID string as base64 raw bytes for a gRPC binary metadata header.
fn repo_id_bin(repo_id: &str) -> String {
    use base64::Engine;
    let uuid = Uuid::parse_str(repo_id).expect("repo_id must be a valid UUID");
    base64::engine::general_purpose::STANDARD.encode(uuid.as_bytes())
}

// ---------------------------------------------------------------------------
// Test: Scenario 1 — Clone a public repo (anonymous, no credential)
// ---------------------------------------------------------------------------
//
// When a user clones a public repository without a credential, the server
// should allow the read operation to pass through.
//
// Note: the auth layer passes anonymous reads through without consulting
// the authorizer (the QUIC transport layer enforces session-level auth).
// This test documents that behaviour.

#[tokio::test]
async fn scenario_1_anonymous_read_public_repo_passes() {
    let authorizer = Arc::new(ScenarioAuthorizer::new());
    authorizer.set_public(REPO_PUBLIC_ALICE);
    let count = Arc::new(AtomicUsize::new(0));
    let mut svc = make_service(authorizer, count.clone());

    // No Bearer token — should pass through for anonymous read
    let resp = svc
        .call(read_request(
            "/lore.storage.v1.StorageService/GetObject",
            None,
            Some(REPO_PUBLIC_ALICE),
        ))
        .await
        .expect("service should respond");

    assert!(
        resp.status().is_success(),
        "anonymous public read should succeed"
    );
    assert_eq!(
        count.load(Ordering::SeqCst),
        1,
        "inner should be called once"
    );
}

// ---------------------------------------------------------------------------
// Test: Scenario 2 — Clone own private repo (owner with valid token)
// ---------------------------------------------------------------------------

#[tokio::test]
async fn scenario_2_owner_reads_own_private_repo() {
    let authorizer = Arc::new(ScenarioAuthorizer::new());
    authorizer.grant_read(USER_ALICE, REPO_PRIVATE_ALICE);
    let count = Arc::new(AtomicUsize::new(0));
    let mut svc = make_service(authorizer, count.clone());
    let token = jwt_for(USER_ALICE);

    let resp = svc
        .call(read_request(
            "/lore.storage.v1.StorageService/GetObject",
            Some(&token),
            Some(REPO_PRIVATE_ALICE),
        ))
        .await
        .expect("service should respond");

    assert_eq!(grpc_status(&resp), 0, "expected OK for owner reading own private repo");
    assert_eq!(
        count.load(Ordering::SeqCst),
        1,
        "inner should be called once"
    );
}

// ---------------------------------------------------------------------------
// Test: Scenario 3 — Clone another user's public repo (anonymous read allowed)
// ---------------------------------------------------------------------------
//
// When a repository is public, the authorizer's `authorize_anonymous_read`
// returns Allowed before the JWT is verified, so even with a token the
// read passes through.

#[tokio::test]
async fn scenario_3_user_reads_others_public_repo() {
    let authorizer = Arc::new(ScenarioAuthorizer::new());
    authorizer.set_public(REPO_PUBLIC_ALICE);
    let count = Arc::new(AtomicUsize::new(0));
    let mut svc = make_service(authorizer, count.clone());
    // Bob can read Alice's public repo without explicit grant
    let token = jwt_for(USER_BOB);

    let resp = svc
        .call(read_request(
            "/lore.storage.v1.StorageService/GetObject",
            Some(&token),
            Some(REPO_PUBLIC_ALICE),
        ))
        .await
        .expect("service should respond");

    let status = grpc_status(&resp);
    assert_eq!(status, 0, "expected OK for reading others' public repo, got status={status}");
    assert_eq!(
        count.load(Ordering::SeqCst),
        1,
        "inner should be called once"
    );
}

// ---------------------------------------------------------------------------
// Test: Scenario 4 — Clone another user's private repo (should be denied)
// ---------------------------------------------------------------------------

#[tokio::test]
async fn scenario_4_user_reads_others_private_repo_denied() {
    let authorizer = Arc::new(ScenarioAuthorizer::new());
    // Bob's private repo — Alice is not granted access
    authorizer.deny_read(USER_ALICE, REPO_PRIVATE_BOB);
    let count = Arc::new(AtomicUsize::new(0));
    let mut svc = make_service(authorizer, count.clone());
    let token = jwt_for(USER_ALICE);

    let resp = svc
        .call(read_request(
            "/lore.storage.v1.StorageService/GetObject",
            Some(&token),
            Some(REPO_PRIVATE_BOB),
        ))
        .await
        .expect("service should respond");

    assert_eq!(
        grpc_status(&resp),
        7, // PERMISSION_DENIED
        "reading another's private repo should be denied"
    );
    assert_eq!(
        count.load(Ordering::SeqCst),
        0,
        "inner should NOT be called when permission is denied"
    );
}

// ---------------------------------------------------------------------------
// Additional: Write to own private repo succeeds
// ---------------------------------------------------------------------------

#[tokio::test]
async fn scenario_5_owner_writes_own_private_repo() {
    let authorizer = Arc::new(ScenarioAuthorizer::new());
    authorizer.grant_read(USER_ALICE, REPO_PRIVATE_ALICE);
    authorizer.grant_write(USER_ALICE, REPO_PRIVATE_ALICE);
    let count = Arc::new(AtomicUsize::new(0));
    let mut svc = make_service(authorizer, count.clone());
    let token = jwt_for(USER_ALICE);

    let resp = svc
        .call(write_request(
            "/lore.storage.v1.StorageService/BranchPush",
            Some(&token),
            Some(REPO_PRIVATE_ALICE),
        ))
        .await
        .expect("service should respond");

    let status = grpc_status(&resp);
    assert_eq!(status, 0, "expected OK for owner writing own private repo, got status={status}");
    assert_eq!(
        count.load(Ordering::SeqCst),
        1,
        "inner should be called once"
    );
}

// ---------------------------------------------------------------------------
// Additional: Write to another's private repo is denied
// ---------------------------------------------------------------------------

#[tokio::test]
async fn scenario_6_user_writes_others_private_repo_denied() {
    let authorizer = Arc::new(ScenarioAuthorizer::new());
    // Only Bob has write access, Alice does not
    authorizer.grant_write(USER_BOB, REPO_PRIVATE_BOB);
    authorizer.deny_write(USER_ALICE, REPO_PRIVATE_BOB);
    let count = Arc::new(AtomicUsize::new(0));
    let mut svc = make_service(authorizer, count.clone());
    let token = jwt_for(USER_ALICE);

    let resp = svc
        .call(write_request(
            "/lore.storage.v1.StorageService/BranchPush",
            Some(&token),
            Some(REPO_PRIVATE_BOB),
        ))
        .await
        .expect("service should respond");

    assert_eq!(
        grpc_status(&resp),
        7, // PERMISSION_DENIED
        "writing another's private repo should be denied"
    );
    assert_eq!(
        count.load(Ordering::SeqCst),
        0,
        "inner should NOT be called when permission is denied"
    );
}

// ---------------------------------------------------------------------------
// Additional: Auth RPCs (ExchangeUserTokenForMultiresourceToken) are handled
// by the auth layer directly, not forwarded to the inner service.
// ---------------------------------------------------------------------------

#[tokio::test]
async fn scenario_7_auth_rpc_exchange_token() {
    let authorizer = Arc::new(ScenarioAuthorizer::new());
    let count = Arc::new(AtomicUsize::new(0));
    let mut svc = make_service(authorizer, count.clone());
    let token = jwt_for(USER_ALICE);

    let resp = svc
        .call(write_request(
            "/epic_urc.UrcAuthApi/ExchangeUserTokenForMultiresourceToken",
            Some(&token),
            None,
        ))
        .await
        .expect("service should respond");

    // Auth RPCs are handled in-process, not forwarded to inner
    assert_eq!(
        count.load(Ordering::SeqCst),
        0,
        "inner should not be called for auth RPCs"
    );
    // Exchange success returns a valid response (grpc-status=0)
    assert_eq!(
        grpc_status(&resp),
        0,
        "token exchange should succeed"
    );
}
