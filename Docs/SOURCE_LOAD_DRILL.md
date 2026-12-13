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

## Larger synthetic asset and merge profile

Run the same script with `SOURCELAB_SOURCE_LOAD_PROFILE=large` to use two 64 MiB
binary fixtures, 256 synthetic 8 KiB file entries under `Content`, and a
separate 16 MiB change on a native review branch. It runs 50 operations at up
to six concurrent operations. Allocate at least 2 GiB of disposable scratch
disk. The `.uasset` filenames model the shape of a content folder; the bytes
are deterministic test data, not serialized Unreal assets.

In addition to the smoke checks, the larger profile validates the exact
directory listing and immutable pin, and times a real SourceLab pull-request
merge alongside pinned reads and a native write to a separate repository. It
checks that stock Lore reports the resulting native target tip, the source
branch did not change and the merged asset can be read at the reported
revision. If SourceLab's final branch-tip fence reports a blocked merge with
no push attempted, the drill checks that both native tips are unchanged and
retries once after all concurrent readers finish. The concurrent attempt
and serial retry are reported separately. A merge timing is an observation,
not a throughput or latency guarantee.

The load fixture uses native bulk staging for setup to keep setup out of the
mixed-operation timing. For a separate measure of the web commit endpoint,
run the stock-Lore `TestOfficialRemoteBulkWebCommitStagesOnlySelectedFiles`
test in `./internal/repoapi` with the same two binary variables. Its
`bulk` case measures the HTTP commit, including the native push, for 256
small additions and one deletion. It clones the exact result and verifies
that an unselected dirty edit and unselected new file stayed out of the
commit. The endpoint passes literal requested paths to Lore in bounded
batches, not a recursive workspace scan. The result is a local small-file
measurement, not a prediction for large binaries or a production latency SLA.

For a deployment rehearsal, use a disposable copy of a representative
Unreal project on separate test storage. Record Lore and SourceLab versions,
working-tree and native storage sizes, asset size distribution, warm versus
cold cache, and concurrent user count. Repeat pinned directory browse, raw
download, native clone, and a two-branch asset merge without overlap at
first, then with concurrent readers and a writer. Compare durations from the
same host and verify the exact target revision and asset digests. Do not
point this synthetic drill at any pre-existing repository.

## Workload and assertions

- The bounded mixed phase runs **31 operations at up to four concurrent
  operations**. It uses exact historical pins for byte-verified web downloads
  and stock Lore clones, while the permitted native writer publishes a new
  tip. Each mixed operation has a 25-second deadline and the mixed phase is
  limited to two minutes. Successful HTTP fixture bodies are streamed through a SHA-256
  verifier with the expected byte size as a bound.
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
high-latency networks, multiple database or API nodes, real Unreal or multi-terabyte
repositories, crash recovery, or every permission transition. Rehearse those
scenarios separately on production-shaped **disposable** hosts and data.

## Repository navigation baseline

Use the same two stock-Lore binary variables with:

```sh
bash scripts/test-source-navigation.sh
```

This serial baseline reuses the isolated SourceLab, SQLite and managed Lore
harness, but creates three distinct private repositories via SourceLab and seeds
their content via the official Lore client. Each has one root README and one
directory with 32, 256, or 1,024 small files. No existing instance or credential
input is accepted. The script prints the checkout and exact binary versions.

Each round measures a serial subset of the HTTP requests that back the
repository browser: by-path lookup, root listing, pinned
README and pinned directory listing. Responses are checked for exact
repository, revision, contents or complete path set as applicable. Metrics
cover each HTTP request through the full response body (including real Lore
work where applicable), excluding JSON verification and fixture setup.
They do not measure DOM rendering, browser networking or page load time.

Each operation reports its first observed request separately and emits
nearest-rank p50/p95 for the next 25 requests, in microseconds. The first
request is **not** a cold-cache measurement; fixture pushes, previous
operations, the OS and the daemon can all warm caches. Repeat on the same
host with the same Lore build and record the fixture size, operation,
first request and repeated percentiles. There is no timing gate; use this to
locate regressions before profiling or running larger real-project drills.

For the specific cold-pinned-tree regression, use
`go test ./cmd/sourcelab -run '^TestOfficialLoreCodeReadsColdHistoricalTree$'`
with those same binary variables. It verifies the older revision is absent
from the web workspace before the read, then checks both immutable listings
against different contents pushed from a disposable native branch. The
companion `TestBrowseTreeFullPinReadsWithoutWorkspaceSync` API test counts
native operations: one local dump on a hit; one local and one authenticated
remote dump on a miss, with no workspace synchronization. It also verifies
that current-tip and ambiguous-prefix requests retain their existing refresh
behavior. Command counts are regression assertions, not production timings.
