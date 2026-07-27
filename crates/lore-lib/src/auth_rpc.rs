//! Handler for Lore UCS auth gRPC RPCs.
//!
//! SourceLab does not implement Lore's full auth exchange protocol. These handlers
//! provide minimal stubs so the Lore CLI can complete the credential exchange flow:
//! the CLI sends its Bearer JWT, and we return it back as the authorization token.
//! The actual authorization decision happens in SourceLabAuthService per-RPC.

use http::Response;
use lore_proto::auth::{
    CheckUserPermissionResponse,
    ExchangeUserTokenForMultiresourceTokenResponse, LookupUserPermissionsResponse,
    ResourcePermission, UserToken,
};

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
/// Build a CheckUserPermission response from a pre-computed list of allowed permissions.
pub fn make_check_permission_response(allowed: Vec<ResourcePermission>) -> Response<Body> {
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

#[cfg(test)]
mod tests {
    use super::*;

    // -----------------------------------------------------------------------
    // is_auth_rpc
    // -----------------------------------------------------------------------

    #[test]
    fn auth_rpc_recognises_exchange_token_path() {
        assert!(is_auth_rpc(
            "/epic_urc.UrcAuthApi/ExchangeUserTokenForMultiresourceToken"
        ));
    }

    #[test]
    fn auth_rpc_recognises_check_permission_path() {
        assert!(is_auth_rpc("/epic_urc.UrcAuthApi/CheckUserPermission"));
    }

    #[test]
    fn auth_rpc_rejects_non_auth_paths() {
        assert!(!is_auth_rpc("/lore.storage.v1.StorageService/GetObject"));
        assert!(!is_auth_rpc("/epic_urc.OtherService/Call"));
        assert!(!is_auth_rpc(""));
    }

    // -----------------------------------------------------------------------
    // exchange_token
    // -----------------------------------------------------------------------

    #[test]
    fn exchange_token_returns_grpc_response() {
        let resp = exchange_token(b"{}", "my-jwt", "user-1", "alice", 9999999999);
        assert_eq!(resp.status(), 200);
        assert_eq!(
            resp.headers().get("content-type").and_then(|v| v.to_str().ok()),
            Some("application/grpc")
        );
        assert_eq!(
            resp.headers().get("grpc-status").and_then(|v| v.to_str().ok()),
            Some("0")
        );
    }

    #[tokio::test]
    async fn exchange_token_embeds_user_token() {
        let resp = exchange_token(b"body", "bearer-jwt-value", "uid-42", "bob", 1111111111);
        let body = resp.into_body();
        let collected = http_body_util::BodyExt::collect(body)
            .await
            .expect("body should collect");
        let frame_bytes = collected.to_bytes();
        let frame = &frame_bytes[..];

        // gRPC frame: 1 byte compression (0) + 4 bytes length + protobuf payload
        assert_eq!(frame[0], 0, "not compressed");
        let payload_len =
            u32::from_be_bytes([frame[1], frame[2], frame[3], frame[4]]) as usize;
        assert!(payload_len > 0, "payload should not be empty");

        let response: ExchangeUserTokenForMultiresourceTokenResponse =
            prost::Message::decode(&frame[5..5 + payload_len])
                .expect("payload should decode");
        let token = response.token.expect("token should be present");
        assert_eq!(token.user_token, "bearer-jwt-value");
        assert_eq!(token.user_id, "uid-42");
        assert_eq!(token.user_name, "bob");
        assert_eq!(token.expires_at, 1111111111);
    }

    // -----------------------------------------------------------------------
    // make_check_permission_response
    // -----------------------------------------------------------------------

    #[tokio::test]
    async fn check_permission_response_with_empty_list() {
        let resp = make_check_permission_response(Vec::new());
        assert_eq!(resp.status(), 200);
        let body = resp.into_body();
        let collected = http_body_util::BodyExt::collect(body)
            .await
            .expect("body should collect");
        let frame_bytes = collected.to_bytes();
        let payload = &frame_bytes[5..]; // skip grpc frame header
        let decoded: CheckUserPermissionResponse =
            prost::Message::decode(payload).expect("should decode");
        assert!(decoded.allowed_resource_permission.is_empty());
        assert!(decoded.denied_resource_permission.is_empty());
    }

    #[tokio::test]
    async fn check_permission_response_with_allowed() {
        let perms = vec![ResourcePermission {
            resource_id: "repo-1".to_string(),
            permission: vec!["read".to_string()],
        }];
        let resp = make_check_permission_response(perms);
        let body = resp.into_body();
        let collected = http_body_util::BodyExt::collect(body)
            .await
            .expect("body should collect");
        let frame_bytes = collected.to_bytes();
        let payload = &frame_bytes[5..];
        let decoded: CheckUserPermissionResponse =
            prost::Message::decode(payload).expect("should decode");
        assert_eq!(decoded.allowed_resource_permission.len(), 1);
        assert_eq!(decoded.allowed_resource_permission[0].resource_id, "repo-1");
        assert_eq!(decoded.allowed_resource_permission[0].permission, vec!["read"]);
    }

    // -----------------------------------------------------------------------
    // lookup_permissions
    // -----------------------------------------------------------------------

    #[tokio::test]
    async fn lookup_permissions_returns_empty() {
        let resp = lookup_permissions();
        assert_eq!(resp.status(), 200);
        let body = resp.into_body();
        let collected = http_body_util::BodyExt::collect(body)
            .await
            .expect("body should collect");
        let frame_bytes = collected.to_bytes();
        let payload = &frame_bytes[5..];
        let decoded: LookupUserPermissionsResponse =
            prost::Message::decode(payload).expect("should decode");
        assert!(decoded.resource_permission.is_empty());
        assert!(decoded.next_page_token.is_none());
    }

    // -----------------------------------------------------------------------
    // encode_grpc_frame  (private fn, visible from inline test module)
    // -----------------------------------------------------------------------

    #[test]
    fn grpc_frame_empty_payload() {
        let frame = encode_grpc_frame(b"");
        assert_eq!(frame.len(), 5);
        assert_eq!(frame[0], 0);
        assert_eq!(u32::from_be_bytes([frame[1], frame[2], frame[3], frame[4]]), 0);
    }

    #[test]
    fn grpc_frame_small_payload() {
        let frame = encode_grpc_frame(b"hello");
        assert_eq!(frame.len(), 10);
        assert_eq!(frame[0], 0);
        assert_eq!(u32::from_be_bytes([frame[1], frame[2], frame[3], frame[4]]), 5);
        assert_eq!(&frame[5..], b"hello");
    }

    #[test]
    fn grpc_frame_large_payload() {
        let payload = vec![0xABu8; 65_000];
        let frame = encode_grpc_frame(&payload);
        assert_eq!(frame.len(), 65_005);
        assert_eq!(frame[0], 0);
        assert_eq!(
            u32::from_be_bytes([frame[1], frame[2], frame[3], frame[4]]),
            65_000
        );
        assert_eq!(&frame[5..], &payload[..]);
    }

    #[test]
    fn grpc_frame_max_short_payload() {
        let payload = vec![0xFFu8; 255];
        let frame = encode_grpc_frame(&payload);
        assert_eq!(frame.len(), 260);
        assert_eq!(u32::from_be_bytes([frame[1], frame[2], frame[3], frame[4]]), 255);
    }

    // -----------------------------------------------------------------------
    // base64url roundtrip (dev-dependency)
    // -----------------------------------------------------------------------

    #[test]
    fn base64url_encode_decode_roundtrip() {
        use base64::Engine;
        let engine = base64::engine::general_purpose::URL_SAFE_NO_PAD;

        let inputs: &[&[u8]] = &[
            b"",
            b"a",
            b"ab",
            b"abc",
            b"hello world",
            b"\x00\x01\x02\xFF\xFE",
            &[0u8; 256],
            b"eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9",
        ];

        for input in inputs {
            let encoded = engine.encode(input);
            let decoded = engine.decode(&encoded).expect("base64url should decode");
            assert_eq!(&decoded, input, "roundtrip failed for {input:?}");
        }
    }

    #[test]
    fn base64url_has_no_padding() {
        use base64::Engine;
        let engine = base64::engine::general_purpose::URL_SAFE_NO_PAD;
        let encoded = engine.encode(b"test-payload");
        assert!(!encoded.contains('='), "URL_SAFE_NO_PAD should not have padding");
    }

    #[test]
    fn base64url_is_url_safe() {
        use base64::Engine;
        let engine = base64::engine::general_purpose::URL_SAFE_NO_PAD;
        let encoded = engine.encode(b"\xFF\xFB\xFF");
        assert!(!encoded.contains('+'), "URL_SAFE should not contain +");
        assert!(!encoded.contains('/'), "URL_SAFE should not contain /");
    }
}
