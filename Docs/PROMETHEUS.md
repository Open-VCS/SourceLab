# Prometheus metrics

VersionLab's metrics are off by default. An operator can enable a separate
loopback-only HTTP listener in the instance TOML:

```toml
[metrics]
bind_address = "127.0.0.1:9091"
bearer_token_file = "/run/secrets/versionlab_metrics_token"
```

Create a dedicated random token for this purpose (for example, generate 32
random bytes with `openssl rand -hex 32` into a protected file). Share the
token file only with VersionLab and the scraper. The token must consist of
32–128 ASCII letters, digits, hyphens, or underscores. It is not a VersionLab
login, personal access token, or Lore credential.

The environment equivalents are `VERSIONLAB_METRICS_BIND_ADDRESS` and
`VERSIONLAB_METRICS_TOKEN_FILE`; a direct `VERSIONLAB_METRICS_TOKEN` takes precedence.
Prefer a mounted file to a token written into TOML or an environment variable.
A listener change, including enable/disable, requires a restart. Rotate a
mounted token file and send `SIGHUP` to VersionLab to reload it without restarting.
An invalid reload keeps the previous valid settings. The browser configuration
API does not expose the token or mounted file path.

Only literal IPv4/IPv6 loopback addresses are accepted; hostnames, wildcards,
and public addresses are rejected. The main VersionLab listener never serves the
metrics. Keep the scraper in the same network namespace as VersionLab (for
example, a trusted scraper sidecar sharing the VersionLab container network
namespace). In an ordinary Docker bridge network, the host's loopback is not
the container's loopback. Do not publish or reverse-proxy this port as a public
endpoint. To collect off-host, use a trusted local collector with remote write
or a private encrypted connection under your own transport policy.

Example [Prometheus scrape configuration](https://prometheus.io/docs/prometheus/latest/configuration/configuration/):

```yaml
scrape_configs:
  - job_name: versionlab
    scrape_interval: 15s
    scrape_timeout: 5s
    static_configs:
      - targets: ["127.0.0.1:9091"]
    authorization:
      type: Bearer
      credentials_file: /run/secrets/versionlab_metrics_token
```

## Signals

- `versionlab_http_requests_total{status_class}`: completed requests on the
  main HTTP listener, by response class (1xx–5xx or other).
- `versionlab_http_request_duration_seconds`: histogram for those requests,
  including time serving streamed responses.
- `versionlab_http_requests_in_flight`: concurrent requests on that listener.
- `versionlab_readiness_checks_total{dependency,result}`: results from actual
  `/ready` probes, for database and Lore. The scrape itself does not run probes
  or contact dependencies. An unchanged counter can mean nobody is probing.

Example queries: `sum(rate(versionlab_http_requests_total[5m]))` for request
rate, `sum(rate(versionlab_http_requests_total{status_class="5xx"}[5m]))` for 5xx
rate, `histogram_quantile(0.95, sum by (le) (rate(versionlab_http_request_duration_seconds_bucket[5m])))`
for tail latency, and `increase(versionlab_readiness_checks_total{result="not_ready"}[5m])`
for recent observed dependency failures. Prometheus's `up` indicates scrape
success, not application readiness.

Counters reset when VersionLab restarts. The exporter has no URL, repository,
account, session, error message, or credential labels. It counts HTTP outcomes,
not gRPC status trailers, does not measure native Lore client transport traffic,
and does not include metrics from the scraper listener or a separate internal
authentication listener. Requests that panic before completion are not counted
as completed requests. The private listener limits concurrent scrapes and
does not enable Go or process collectors.
