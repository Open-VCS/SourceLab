# Local Git / Lore snapshot proof

This package is a local preparation primitive, not a configured mirror or a
network transport. It has no scheduler, credential handling, ref publication,
or remote conflict resolution. Never give LoreCandidate a live checkout; it
can alter its disposable checkout before detecting a failed or mismatched
candidate. GitCandidate writes local objects without moving an existing ref.

The digest covers only ordered UTF-8 path bytes, executable mode and exact
regular file content, not author, message, ACLs, timestamps, Git history,
Lore metadata, or repository settings. Each new candidate has a single
destination parent (or is the initial commit) and a provenance trailer
identifying the pinned source revision. Equal contents are a no-op.

The proof is deliberately bounded to 4,096 files, 64 MiB of payload, and
per-command time and metadata limits. It refuses Git LFS pointers instead of
pretending to have mirrored the asset, symlinks/submodules, unsupported Lore
nodes or modes, and empty explicit directories. It rejects .git/.lore path
components, nonportable names, and case/Unicode aliases. This is not a
replacement for production-scale batching, transport authorisation,
conflict handling, or end-to-end remote testing.

Run the local stock-Lore integration test:
```sh
SOURCELAB_TEST_LORE=/path/to/lore go test -count=1 ./internal/mirrorbridge
```
