# Source hosting concurrency drill

Run this small, repeatable check before comparing changes to SourceLab's
repository serving and permissions. Use the Go version in `go.mod` and the
official, unmodified Lore CLI and daemon pinned by `config/lore.version`.

```sh
SOURCELAB_TEST_LORE=/absolute/path/to/lore \
SOURCELAB_TEST_LORESERVER=/absolute/path/to/loreserver \
bash scripts/test-source-load.sh
```

The drill starts the current SourceLab code, a real supervised Lore daemon
and SQLite on loopback. It creates **two private repositories**, each with a
different 256 KiB asset, and four disposable identities: owner, reader,
writer and nonmember. An isolated certificate trust path, native credentials,
web sessions, database and working trees are generated only for the fixture.
There is no target URL, existing volume, or credential input for pointing the
drill at a live instance. The Go toolchain may download build dependencies
on the first run; no fixture data is sent to an external service.

## Workload and assertions

- The bounded mixed phase runs **31 operations at up to four concurrent
  operations**. It uses exact historical pins for byte-verified web downloads
  and stock Lore clones, while the permitted native writer publishes a new
  tip. Each mixed operation has a 25-second deadline and the mixed phase is
  limited to two minutes. Successful HTTP fixture bodies are capped at their
  expected size; the drill does not stream an unlimited dataset.
- The reader can read the collaboration repository, but both a web commit
  and a real native push are denied. The denied native push uses a separate
  branch, so a conflict with the legitimate writer cannot masquerade as a
  permission denial. The unrelated identity gets neither
  web content nor a native clone of the second private repository.
- At the end, the shared branch is exactly the authorised writer's native
  revision and the two other checked branch tips are unchanged. The runner fails on an
  unexpected allow, denial, wrong revision, or payload mismatch.

It reports wall time, peak concurrent operations and p50/p95 elapsed times by
operation type. Timing covers the observable client operation, including
native CLI startup or byte verification where applicable. The comparison is
descriptive: two clone samples or one write are not statistically meaningful
estimates of tail latency. Do not assign an SLA from this test.

Disk reporting is the logical byte size of the isolated server test directory
before the mixed phase and after graceful shutdown, not allocated filesystem
blocks or an instantaneous high-water mark. On Linux with readable procfs
the drill samples web and managed `loreserver` RSS about every 50 ms. These
are process-level observations; they exclude transient client and child CLI
processes and can miss shorter peaks. Compare results on the same host and
without competing work where possible.

## Coverage boundary

This is an evidence-producing, bounded concurrency and isolation regression
check, not a production load rating. It does not exercise sustained traffic,
high-latency networks, multiple database or API nodes, large or multi-terabyte
repositories, crash recovery, or every permission transition. Rehearse those
scenarios separately on production-shaped **disposable** hosts and data.
