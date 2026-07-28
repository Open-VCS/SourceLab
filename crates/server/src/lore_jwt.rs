//! Minimal HS256 JWT minting for the Lore protocol boundary.
//!
//! Kept dependency-free because the workspace already supplies the required
//! serialization and secure random source. Tokens are only minted here; their
//! verification belongs to the Lore host boundary.

use serde::Serialize;

const JWT_HEADER: &str = "{\"alg\":\"HS256\",\"typ\":\"JWT\",\"kid\":\"sourcelab\"}";

/// Minimal claims for one-hour Lore session tokens.
#[derive(Serialize)]
struct LoreTokenClaims<'a> {
    sub: &'a str,
    aud: &'static str,
    iss: &'static str,
    iat: i64,
    exp: i64,
    env: &'static str,
    name: &'a str,
    username: &'a str,
    preferred_username: &'a str,
}

#[derive(Serialize)]
struct ManagedTokenClaims {
    sub: String,
    aud: Vec<String>,
    iss: String,
    iat: i64,
    exp: i64,
    jti: String,
    scope: String,
    env: String,
    name: String,
    username: String,
    preferred_username: String,
}

/// Mints a one-hour HS256 JWT for a SourceLab user.
#[must_use]
pub fn mint(secret: &str, user_id: &str, username: &str, now: i64) -> String {
    let claims = LoreTokenClaims {
        sub: user_id,
        aud: "lore",
        iss: "sourcelab",
        iat: now,
        exp: now + 60 * 60,
        env: "",
        name: username,
        username,
        preferred_username: username,
    };
    encode_jwt(secret, &claims)
}

#[allow(clippy::too_many_arguments)]
pub fn mint_managed(
    secret: &str,
    user_id: &str,
    username: &str,
    jti: &str,
    scope: &str,
    now: i64,
    exp: i64,
    hostname: &str,
) -> String {
    let mut aud = vec!["lore".to_string()];
    if !hostname.is_empty() {
        aud.push(hostname.to_string());
    }
    let claims = ManagedTokenClaims {
        sub: user_id.to_string(),
        aud,
        iss: "sourcelab".to_string(),
        iat: now,
        exp,
        jti: jti.to_string(),
        scope: scope.to_string(),
        env: String::new(),
        name: username.to_string(),
        username: username.to_string(),
        preferred_username: username.to_string(),
    };
    encode_jwt(secret, &claims)
}

fn encode_jwt(secret: &str, claims: &impl Serialize) -> String {
    let encoded_header = base64url(JWT_HEADER.as_bytes());
    let claims_json = serde_json::to_vec(claims).expect("JWT claims are serializable");
    let encoded_claims = base64url(&claims_json);
    let signing_input = format!("{encoded_header}.{encoded_claims}");
    let signature = hmac_sha256(secret.as_bytes(), signing_input.as_bytes());
    format!("{signing_input}.{}", base64url(&signature))
}

/// Parsed claims from a managed JWT.
pub struct ParsedTokenClaims {
    /// User ID from the `sub` claim.
    pub sub: String,
    /// JWT ID from the `jti` claim.
    pub jti: String,
    /// Canonical scopes from the `scope` claim.
    pub scope: String,
}

/// Verifies a managed JWT and returns its claims.
pub fn verify_managed(secret: &str, token: &str) -> Result<ParsedTokenClaims, String> {
    let parts: Vec<&str> = token.split('.').collect();
    if parts.len() != 3 {
        return Err("invalid JWT structure".to_string());
    }
    let signing_input = format!("{}.{}", parts[0], parts[1]);
    let expected_sig = hmac_sha256(secret.as_bytes(), signing_input.as_bytes());
    if base64url(&expected_sig) != parts[2] {
        return Err("invalid JWT signature".to_string());
    }
    let payload = decode_base64url(parts[1]).map_err(|_| "invalid base64url".to_string())?;
    let claims: serde_json::Value =
        serde_json::from_slice(&payload).map_err(|_| "invalid JSON".to_string())?;
    let sub = claims
        .get("sub")
        .and_then(|v| v.as_str())
        .ok_or_else(|| "missing sub".to_string())?
        .to_string();
    let jti = claims
        .get("jti")
        .and_then(|v| v.as_str())
        .ok_or_else(|| "missing jti".to_string())?
        .to_string();
    let scope = claims
        .get("scope")
        .and_then(|v| v.as_str())
        .ok_or_else(|| "missing scope".to_string())?
        .to_string();
    let exp = claims
        .get("exp")
        .and_then(|v| v.as_i64())
        .ok_or_else(|| "missing exp".to_string())?;
    if exp < chrono::Utc::now().timestamp() {
        return Err("token expired".to_string());
    }
    Ok(ParsedTokenClaims { sub, jti, scope })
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

fn base64url(bytes: &[u8]) -> String {
    const TABLE: &[u8; 64] = b"ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_";
    let mut output = String::with_capacity(bytes.len().div_ceil(3) * 4);
    for chunk in bytes.chunks(3) {
        let value = (u32::from(chunk[0]) << 16)
            | (u32::from(*chunk.get(1).unwrap_or(&0)) << 8)
            | u32::from(*chunk.get(2).unwrap_or(&0));
        output.push(char::from(TABLE[((value >> 18) & 0x3f) as usize]));
        output.push(char::from(TABLE[((value >> 12) & 0x3f) as usize]));
        if chunk.len() > 1 {
            output.push(char::from(TABLE[((value >> 6) & 0x3f) as usize]));
        }
        if chunk.len() > 2 {
            output.push(char::from(TABLE[(value & 0x3f) as usize]));
        }
    }
    output
}

fn hmac_sha256(key: &[u8], message: &[u8]) -> [u8; 32] {
    const BLOCK_SIZE: usize = 64;
    let mut key_block = [0_u8; BLOCK_SIZE];
    if key.len() > BLOCK_SIZE {
        key_block[..32].copy_from_slice(&sha256(key));
    } else {
        key_block[..key.len()].copy_from_slice(key);
    }
    let mut inner = Vec::with_capacity(BLOCK_SIZE + message.len());
    inner.extend(key_block.iter().map(|byte| byte ^ 0x36));
    inner.extend_from_slice(message);
    let inner_hash = sha256(&inner);

    let mut outer = Vec::with_capacity(BLOCK_SIZE + inner_hash.len());
    outer.extend(key_block.iter().map(|byte| byte ^ 0x5c));
    outer.extend_from_slice(&inner_hash);
    sha256(&outer)
}

fn sha256(input: &[u8]) -> [u8; 32] {
    const INITIAL: [u32; 8] = [
        0x6a09e667, 0xbb67ae85, 0x3c6ef372, 0xa54ff53a, 0x510e527f, 0x9b05688c, 0x1f83d9ab,
        0x5be0cd19,
    ];
    const K: [u32; 64] = [
        0x428a2f98, 0x71374491, 0xb5c0fbcf, 0xe9b5dba5, 0x3956c25b, 0x59f111f1, 0x923f82a4,
        0xab1c5ed5, 0xd807aa98, 0x12835b01, 0x243185be, 0x550c7dc3, 0x72be5d74, 0x80deb1fe,
        0x9bdc06a7, 0xc19bf174, 0xe49b69c1, 0xefbe4786, 0x0fc19dc6, 0x240ca1cc, 0x2de92c6f,
        0x4a7484aa, 0x5cb0a9dc, 0x76f988da, 0x983e5152, 0xa831c66d, 0xb00327c8, 0xbf597fc7,
        0xc6e00bf3, 0xd5a79147, 0x06ca6351, 0x14292967, 0x27b70a85, 0x2e1b2138, 0x4d2c6dfc,
        0x53380d13, 0x650a7354, 0x766a0abb, 0x81c2c92e, 0x92722c85, 0xa2bfe8a1, 0xa81a664b,
        0xc24b8b70, 0xc76c51a3, 0xd192e819, 0xd6990624, 0xf40e3585, 0x106aa070, 0x19a4c116,
        0x1e376c08, 0x2748774c, 0x34b0bcb5, 0x391c0cb3, 0x4ed8aa4a, 0x5b9cca4f, 0x682e6ff3,
        0x748f82ee, 0x78a5636f, 0x84c87814, 0x8cc70208, 0x90befffa, 0xa4506ceb, 0xbef9a3f7,
        0xc67178f2,
    ];

    let bit_length = (input.len() as u64) * 8;
    let mut padded = input.to_vec();
    padded.push(0x80);
    while !(padded.len() + 8).is_multiple_of(64) {
        padded.push(0);
    }
    padded.extend_from_slice(&bit_length.to_be_bytes());

    let mut state = INITIAL;
    for chunk in padded.chunks_exact(64) {
        let mut words = [0_u32; 64];
        for (index, word) in words.iter_mut().take(16).enumerate() {
            *word = u32::from_be_bytes(chunk[index * 4..index * 4 + 4].try_into().expect("word"));
        }
        for index in 16..64 {
            let sigma0 = words[index - 15].rotate_right(7)
                ^ words[index - 15].rotate_right(18)
                ^ (words[index - 15] >> 3);
            let sigma1 = words[index - 2].rotate_right(17)
                ^ words[index - 2].rotate_right(19)
                ^ (words[index - 2] >> 10);
            words[index] = words[index - 16]
                .wrapping_add(sigma0)
                .wrapping_add(words[index - 7])
                .wrapping_add(sigma1);
        }
        let mut work = state;
        for index in 0..64 {
            let sigma1 =
                work[4].rotate_right(6) ^ work[4].rotate_right(11) ^ work[4].rotate_right(25);
            let choice = (work[4] & work[5]) ^ ((!work[4]) & work[6]);
            let temp1 = work[7]
                .wrapping_add(sigma1)
                .wrapping_add(choice)
                .wrapping_add(K[index])
                .wrapping_add(words[index]);
            let sigma0 =
                work[0].rotate_right(2) ^ work[0].rotate_right(13) ^ work[0].rotate_right(22);
            let majority = (work[0] & work[1]) ^ (work[0] & work[2]) ^ (work[1] & work[2]);
            let temp2 = sigma0.wrapping_add(majority);
            work = [
                temp1.wrapping_add(temp2),
                work[0],
                work[1],
                work[2],
                work[3].wrapping_add(temp1),
                work[4],
                work[5],
                work[6],
            ];
        }
        for (value, work_value) in state.iter_mut().zip(work) {
            *value = value.wrapping_add(work_value);
        }
    }
    let mut output = [0_u8; 32];
    for (index, value) in state.iter().enumerate() {
        output[index * 4..index * 4 + 4].copy_from_slice(&value.to_be_bytes());
    }
    output
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn hmac_sha256_matches_rfc_4231_test_vector() {
        let signature = hmac_sha256(&[0x0b; 20], b"Hi There");
        assert_eq!(
            signature,
            [
                0xb0, 0x34, 0x4c, 0x61, 0xd8, 0xdb, 0x38, 0x53, 0x5c, 0xa8, 0xaf, 0xce, 0xaf, 0x0b,
                0xf1, 0x2b, 0x88, 0x1d, 0xc2, 0x00, 0xc9, 0x83, 0x3d, 0xa7, 0x26, 0xe9, 0x37, 0x6c,
                0x2e, 0x32, 0xcf, 0xf7,
            ]
        );
    }

    #[test]
    fn mint_encodes_json_claims() {
        let token = mint("test-secret", "user-id", "user-name", 0);
        let (_, payload_and_signature) = token.split_once('.').expect("JWT header");
        assert!(
            payload_and_signature.starts_with("eyJzdWIi"),
            "JWT payload must begin with a JSON object"
        );
    }

    #[test]
    fn mint_managed_creates_valid_jwt_with_default_hostname() {
        let now = chrono::Utc::now().timestamp();
        let token = mint_managed("test-secret", "user-1", "Alice", "jti-123", "lore:read", now, now + 3600, "");
        let parts: Vec<&str> = token.split('.').collect();
        assert_eq!(parts.len(), 3, "JWT must have 3 parts");
        let claims = verify_managed("test-secret", &token).unwrap();
        assert_eq!(claims.sub, "user-1");
        assert_eq!(claims.jti, "jti-123");
        assert_eq!(claims.scope, "lore:read");
    }

    #[test]
    fn mint_managed_with_hostname_includes_aud() {
        let now = chrono::Utc::now().timestamp();
        let token = mint_managed("secret", "uid", "user", "jti", "scope", now, now + 3600, "myhost.local");
        let parts: Vec<&str> = token.split('.').collect();
        let payload_b64 = parts[1];
        let payload = decode_base64url(payload_b64).unwrap();
        let claims: serde_json::Value = serde_json::from_slice(&payload).unwrap();
        assert_eq!(claims["aud"], serde_json::json!(["lore", "myhost.local"]));
    }

    #[test]
    fn verify_managed_rejects_bad_signature() {
        let now = chrono::Utc::now().timestamp();
        let token = mint_managed("secret1", "uid", "u", "jti", "scope", now, now + 3600, "");
        assert!(verify_managed("secret2", &token).is_err());
    }

    #[test]
    fn verify_managed_rejects_malformed_token() {
        assert!(verify_managed("secret", "not-a-valid-jwt").is_err());
        assert!(verify_managed("secret", "only.two.parts.here").is_err());
    }

    #[test]
    fn base64url_roundtrip() {
        let input = b"hello world";
        let encoded = base64url(input);
        let decoded = decode_base64url(&encoded).unwrap();
        assert_eq!(decoded, input);
    }

    #[test]
    fn verify_managed_rejects_invalid_claims_json() {
        // Token with valid header and signature but invalid JSON in payload
        let payload = base64url(b"not-valid-json");
        let header_b64 = base64url(JWT_HEADER.as_bytes());
        let signing_input = format!("{}.{}", header_b64, payload);
        let sig = base64url(&hmac_sha256(b"secret", signing_input.as_bytes()));
        let token = format!("{}.{}", signing_input, sig);
        assert!(verify_managed("secret", &token).is_err());
    }
}
