# Share the native Lore TCP port with authentication

SourceLab can optionally route TLS by Server Name Indication (SNI) on the
existing native TCP port. The hostname, not an HTTP header, selects a backend:

| Endpoint | Router and public transport |
| --- | --- |
| `https://sourcelab.example.com` | Existing public web route, such as Cloudflare Tunnel to SourceLab's port 8080 |
| `lores://lore.example.com:41337` | Direct TCP 41337; SourceLab passes TLS through to official Lore on loopback TCP 41338 |
| `https://loreauth.example.com:41337` | Direct TCP 41337; SourceLab passes TLS to its dedicated loopback HTTPS listener |
| Native QUIC | Direct UDP 41337; official Lore still terminates QUIC itself |

This is not gRPC over a public Tunnel hostname. [Cloudflare does not support
public-hostname Tunnel deployments for
gRPC](https://developers.cloudflare.com/cloudflare-one/networks/connectors/cloudflare-tunnel/use-cases/grpc/).
Keep the website on Tunnel, but point both native hostnames directly to the
same public IP using **DNS-only** records. Do not point the native hostnames
at Nginx's HTTP proxy or publish the loopback backend ports to the host. The
existing TCP and UDP firewall openings for native Lore are sufficient.

## Before enabling

- Leave this disabled for existing deployments unless you need the shared port.
- Have a certificate and matching key for each publicly advertised hostname.
  It is fine to use one SAN certificate for both. Mount private keys read-only
  and ensure the container's existing non-root user can read them. Use a
  fullchain PEM for HTTPS authentication and the existing [native TLS
  certificate settings](DEPLOYMENT.md#tls-modes) for Lore. SourceLab validates
  the HTTPS authentication chain against its system trust bundle and checks
  both routes under TLS before reporting ready. A private CA must already be
  trusted by clients and included in the configured CA bundle; certificates
  generated for internal loopback HTTPS are not automatically trusted
  externally. Restart after the mounted certificates renew.
- Map both native hostnames to loopback **inside the SourceLab container**.
  This mapping does not affect external DNS. Supervisor auth callbacks and
  managed Lore operations take the same TLS routes locally without going out
  through the public network. Use a wildcard bind address such as
  `0.0.0.0` so it accepts both loopback and the container's public port mapping.
- Existing SourceLab-managed checkouts created with a loopback Lore address
  are updated on first use after enabling shared-port mode. SourceLab verifies
  the repository identity before changing the stored endpoint. This does not
  create new repositories, move data, edit external copies, or rewrite mirror
  destinations. If a checkout was pinned to an unrelated address, it is not
  automatically repointed.
- Leave the signing issuer unchanged on an existing deployment. The example
  moves discovery and JWKS, but leaves the SourceLab website as the signing
  issuer and browser approval origin. A new authentication or discovery URL
  changes how stock clients look up saved credentials; sign in again if the
  old identity is not found.

## Portainer Compose example

This is a SourceLab-only stack example for the hostnames above. Keep your
current database URL, secrets, backup configuration, and data bind mount.
Set `SOURCELAB_IMAGE` to a tested image tag or digest that includes the
feature before deploying. Nothing here changes Cloudflare, Oracle or
Portainer by itself. Keep the existing Tunnel route to web port 8080.

```yaml
services:
  sourcelab:
    image: "${SOURCELAB_IMAGE:?Set a tested SourceLab image tag or digest}"
    container_name: sourcelab
    restart: unless-stopped
    security_opt:
      - "no-new-privileges:true"
    cap_drop:
      - ALL
    extra_hosts:
      - "lore.example.com:127.0.0.1"
      - "loreauth.example.com:127.0.0.1"
    ports:
      - "8080:8080"
      - "41337:41337/tcp"
      - "41337:41337/udp"
    volumes:
      - /absolute/path/to/sourcelab:/data
      - /absolute/path/to/sourcelab-tls:/run/sourcelab-tls:ro
    environment:
      SOURCELAB_PUBLIC_URL: https://sourcelab.example.com
      SOURCELAB_LORE_PUBLIC_URL: lores://lore.example.com:41337
      SOURCELAB_LORE_AUTH_URL: https://loreauth.example.com:41337
      SOURCELAB_LORE_AUTH_DISCOVERY_ISSUER: https://loreauth.example.com:41337
      SOURCELAB_LORE_AUTH_JWKS_URL: https://loreauth.example.com:41337/.well-known/jwks.json
      SOURCELAB_LORE_BIND_HOST: "0.0.0.0"
      SOURCELAB_LORE_PORT: "41337"
      SOURCELAB_LORE_SHARED_PORT_ENABLED: "true"
      SOURCELAB_LORE_TLS_CERT_FILE: /run/sourcelab-tls/lore-fullchain.pem
      SOURCELAB_LORE_TLS_KEY_FILE: /run/sourcelab-tls/lore-key.pem
      SOURCELAB_LORE_SHARED_AUTH_CERT_FILE: /run/sourcelab-tls/auth-fullchain.pem
      SOURCELAB_LORE_SHARED_AUTH_KEY_FILE: /run/sourcelab-tls/auth-key.pem
    healthcheck:
      test: ["CMD", "sourcelab", "healthcheck", "--ready"]
      interval: 30s
      timeout: 5s
      retries: 5
      start_period: 10s
```

Do not add the auth hostname to the web Trusted Login Proxies list. If your
Tunnel can already reach an internal/private port 8080, restrict the published
web port to that interface or keep your existing web mapping rather than
exposing another public port.

## Settings and diagnostics

| TOML | Default |
| --- | --- |
| `lore.shared_port_enabled` | `false` |
| `lore.port` | `41337`; both advertised origins must explicitly use this port in shared-port mode |
| `lore.shared_port_grpc_port` | `41338`; loopback TCP only |
| `lore.shared_port_auth_port` | `0`; select an available loopback TCP port |
| `security.lore_shared_auth_cert_file` | Empty; mandatory when enabled |
| `security.lore_shared_auth_key_file` | Empty; mandatory when enabled |

Use **Administration → Settings → Network and Lore** to inspect the routing
mode and ports. Certificate paths are managed in the deployment, and
environment variables take precedence over saved TOML settings. Restart to
apply networking or certificate changes. The router uses high ports and does
not require root or added container capabilities.

Startup checks for invalid or duplicate settings, certificate and trust errors,
and real bind conflicts. Readiness verifies the authenticated Lore TCP route
and checks the auth route returns a framed HTTP/2 gRPC response with its final
`grpc-status` trailer. The startup log records when both routes pass. This
local probe cannot establish that public DNS, firewall, or NAT permits
outside connections, and it does not independently measure QUIC readiness.

TCP backends see the local router's address. SourceLab does not add PROXY
protocol, trust request forwarding headers, or use them as identity. Per-IP
auditing and rate limits applied to those backend sockets cannot distinguish
TCP clients; apply any source-IP network controls before the router. QUIC is
not forwarded by the router. Actual UDP client-address visibility depends on
the container engine and network. Unknown or missing SNI is rejected; there
is no default backend. Pending ClientHello inspection is time- and size-bounded,
and the router caps active TCP connections. These bounds do not replace
network-level denial-of-service controls.
