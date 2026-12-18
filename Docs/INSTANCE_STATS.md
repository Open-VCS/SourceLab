# Instance stats and usage

Instance administrators can open **Server settings → Stats and usage**. The
dedicated page reports live account, repository and collaboration counts,
package usage and a small operational snapshot. **Refresh statistics** reads
the latest values. The page is not a replacement for continuous monitoring.

- **CPU and RAM:** SourceLab collects a sample every five seconds on Linux. When
  cgroup v2 usage counters are accessible, CPU, memory and any finite memory
  limit describe that control group. It can include other services depending on
  the deployment. Otherwise CPU and resident memory describe only the SourceLab
  process, not the Lore child process. 100% CPU means one fully used logical
  core. An unsupported or not-yet-sampled value displays as unavailable, not 0.
  The browser refreshes resource readings every five seconds while the tab is
  visible. A sample 15 seconds old or older is labelled delayed, even if it
  is newer than the last one displayed. The browser computes its initial age
  from the server clock and keeps the last values and sample timestamp. A
  failed poll is reported immediately, even before the first sample. A
  successful read with no current sample is distinguished from a failed
  request. Neither substitutes zero for missing measurements. Access denial
  clears the snapshot and stops polling. Repository and account totals only
  refresh when requested. If the first snapshot fails because the
  server is temporarily unavailable, the page retries while visible, with a
  retry backoff capped at one minute. It does not retry an access denial.
- **Lore data volume:** Capacity, used space and available space come from the
  filesystem reporting usage for the configured Lore data directory. These
  values cover the whole backing filesystem (including unrelated files) and
  can include filesystem-reserved blocks not available to the service.
- **HTTP response rate:** Body bytes of completed main-listener SourceLab HTTP
  responses are averaged over the sampling window. Headers, TLS, inbound traffic
  and native Lore transfers are excluded. A large streaming response contributes
  when it finishes; this is not network interface bandwidth.
- **Packages:** Active package versions and their logical uploaded payload sizes
  are counted from the database, regardless of package storage backend. This
  excludes removed versions, backing-store overhead, Lore files and backups.
- **Repository ranking:** SourceLab ranks up to 10 provisioned repositories by
  the latest measured default-branch tracked bytes from the last 24 hours. It
  shows measurement dates, coverage and the count of stale results excluded.
  Older active repositories without a verified native ID remain unmeasured.
  Logical bytes are not physical storage: they do not include history and do
  not deduct any shared or deduplicated data. An unavailable measurement does
  not count as zero. Archived repositories may appear in the ranking.
- **System:** The database engine and version of the available Lore CLI are
  informational. The CLI version probe does not check native server health.

Under **Administration → Instance overview**, choose **Check readiness** for a
one-time check of the existing `/ready` endpoint. It makes no request until
selected and does not poll. The result is independent of the counts snapshot:
the database and native Lore server show their reported states (or **Not
reported** when absent). The timestamp is when the browser received the
result, not a heartbeat. A failed request means readiness could not be
verified, not that either dependency is down. This check says nothing about
runners, mirrors, backup integrity, or a particular repository.

The read-only `GET /api/v1/admin/stats` requires a live instance-admin session
and cannot be cached. It returns no repository contents or filesystem paths.
Resource sampling is separate from the request; loading this page does not scan
repository trees.

The lightweight `GET /api/v1/admin/stats/resources` includes the server
observation time (`observed_at`) separately from the sampler timestamp.
