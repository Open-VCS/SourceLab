//! Handler for Lore UCS auth gRPC RPCs.
//!
//! SourceLab does not implement Lore's full auth exchange protocol. These handlers
//! provide minimal stubs so the Lore CLI can complete the credential exchange flow:
//! the CLI sends its Bearer JWT, and we return it back as the authorization token.
//! The actual authorization decision happens in SourceLabAuthService per-RPC.

use http::Response;
use http_body_util::BodyExt;
use lore_proto::auth::{
    CheckUserPermissionRequest, CheckUserPermissionResponse,
    ExchangeUserTokenForMultiresourceTokenResponse, LookupUserPermissionsResponse,
    ResourcePermission, UserToken,
};
use prost::Message;
use tonic::Status;
use tonic::body::Body;

/// Returns true when the gRPC URI path is a UCS auth RPC the caller should handle directly.
pub fn is_auth_rpc(path: &str) -> bool {
    path.starts_with("/epic_urc.UrcAuthApi/")
}

/// Handle `/epic_urc.UrcAuthApi/ExchangeUserTokenForMultiresourceToken`.
///
/// Returns the same JWT as the authz token. The client stores this and sends it
/// as a Bearer header on subsequent RPCs, where SourceLabAuthService enforces
/// revocation, scope, and permission checks.
pub fn exchange_token(
    _body: &[u8],
    user_token: &str,
    user_id: &str,
    user_name: &str,
    expires_at: i64,
) -> Response<Body> {
    let token = UserToken {
        user_token: user_token.to_string(),
        expires_at,
        user_id: user_id.to_string(),
        user_name: user_name.to_string(),
    };
    let response = ExchangeUserTokenForMultiresourceTokenResponse { token: Some(token) };
    encode_response(response)
}

/// Handle `/epic_urc.UrcAuthApi/CheckUserPermission`.
///
/// Handle `/epic_urc.UrcAuthApi/CheckUserPermission`.
pub fn check_permission(body: &[u8]) -> Response<Body> {
    let mut allowed: Vec<ResourcePermission> = Vec::new();
    if let Ok(req) = CheckUserPermissionRequest::decode(body) {
        allowed = req.resource_id.iter().map(|rid| ResourcePermission {
            resource_id: rid.clone(),
            permission: vec!["read".to_string(), "write".to_string()],
        }).collect();
    }
    if allowed.is_empty() {
        allowed.push(ResourcePermission {
            resource_id: String::new(),
            permission: vec!["read".to_string(), "write".to_string()],
        });
    }
    encode_response(CheckUserPermissionResponse {
        allowed_resource_permission: allowed,
        denied_resource_permission: Vec::new(),
    })
}

/// Handle `/epic_urc.UrcAuthApi/LookupUserPermissions`.
pub fn lookup_permissions() -> Response<Body> {
    let response = LookupUserPermissionsResponse {
        resource_permission: Vec::new(),
        next_page_token: None,
    };
    encode_response(response)
}

/// Encode a protobuf message into a gRPC response.
fn encode_response<T: prost::Message>(msg: T) -> Response<Body> {
    let mut buf: Vec<u8> = Vec::new();
    msg.encode(&mut buf).ok();
    let full = encode_grpc_frame(&buf);
    let inner = http_body_util::Full::new(bytes::Bytes::from(full));
    Response::builder()
        .status(200)
        .header("content-type", "application/grpc")
        .header("grpc-status", "0")
        .body(Body::new(inner))
        .expect("gRPC response must build")
}
/// Prepend the gRPC 5-byte frame header (compression flag + length).
fn encode_grpc_frame(payload: &[u8]) -> Vec<u8> {
    let len: u32 = payload.len() as u32;
    let mut frame = Vec::with_capacity(5 + payload.len());
    frame.push(0); // not compressed
    frame.extend_from_slice(&len.to_be_bytes());
    frame.extend_from_slice(payload);
    frame
}
