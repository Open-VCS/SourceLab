# Stock Lore revocation limits

VersionLab verifies and revokes managed Lore tokens in its own database. The
unmodified upstream Lore server (`loreserver` 0.15.0) has no token-revocation
list or session-kill RPC:

- It validates a JWT's signature, `iss`, `aud`, `exp`, and authorization
  claims. It does not consult VersionLab's `lore_tokens` records.
- A gRPC request that carries an already-issued JWT remains acceptable until
  the token expires, even after VersionLab marks the token revoked.
- A QUIC connection authenticates when it is established and is not rechecked
  against VersionLab on every stream. Revoking a token therefore cannot close
  an already-open QUIC session through supported upstream APIs.
- The server caches issuer signing keys and re-fetches on an unknown key id.
  Removing a key from the JWKS does not guarantee immediate rejection of tokens
  signed by an already-cached key.

## Required mitigations until upstream adds revocation

1. Keep managed token lifetimes short and re-mint as needed.
2. Treat revocation as effective for new connections immediately and for
   already-open sessions only at token expiry or connection teardown.
3. Record this window in operator/security documentation and audit output.
4. Do not claim that deleting a VersionLab token terminates an active native
   Lore session.

Resolving this inside VersionLab would require either an upstream-supported
revocation/session API or a VersionLab-authored Lore transport implementation,
both outside this package. The supervisor does not patch or fork Lore.
