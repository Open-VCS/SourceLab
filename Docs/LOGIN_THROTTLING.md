# Web sign-in throttling

VersionLab always limits web password sign-in at `POST /api/v1/auth/login`.
This does not change existing sessions, sign-up, native Lore authorization,
device approvals, or personal/repository token handling.

- Each client can make a burst of 30 requests and regains one slot every two
  seconds. An entire IPv6 /64 shares a client budget. Same-origin validation
  still applies. Admitted malformed requests count towards the client budget.
- Each account can make a burst of eight failed password attempts and regains
  one slot every 15 seconds. Username and email resolve to the same account
  budget. Unrecognized identifiers receive the same budget using the
  normalized input; successful password checks do not consume account budget.
- VersionLab does not queue expensive verification when its four password
  verifier slots are occupied. It responds with a generic `429` and a
  `Retry-After` interval. Retrying before replenishment does not extend the
  cooldown. A targeted account or a shared client may still be temporarily
  delayed. This is short throttling, not permanent account lockout.
- Limiting is process-local, resets on restart, and is not cluster-wide. Each
  dimension holds at most 4,096 keyed entries; idle entries are pruned after
  five minutes during subsequent requests. At capacity, new keys temporarily
  get `429` rather than discarding active throttles. Edge rate limits are
  still useful for large public or multi-replica deployments.
- Logs report only a periodic aggregate number of denials, with no account,
  client address, or password. Login bodies cannot exceed 16 KiB.

## Behind a trusted reverse proxy

With the default empty trust list, VersionLab uses only the connected peer
address and ignores forwarding headers. If you run a proxy, this may put its
visitors in one shared client budget. Configure only the exact source IP
addresses of reverse proxies you control and which VersionLab actually sees:

```toml
[authentication]
login_trusted_proxies = ["192.0.2.10"]
```

The corresponding environment override is
`VERSIONLAB_LOGIN_TRUSTED_PROXIES` (comma-separated). Changing the trust list
requires restarting VersionLab. Specify literal IPv4 or IPv6 addresses only,
not a subnet, interface, hostname, or wildcard.

Ensure the reverse proxy sets `X-Forwarded-For` from the verified socket peer
or appends that peer to a correctly maintained chain. Never trust a proxy
that merely passes through the client's original header. VersionLab reads
from the right and stops at the first hop outside its configured trust list.
An absent, ambiguous or malformed trusted suffix falls back to the direct
peer. It does not consult `Forwarded`, `X-Real-IP`, or a vendor-specific
header. Keep untrusted clients from connecting via an address configured as a
trusted proxy (including shared NAT devices or a shared local bridge IP).
