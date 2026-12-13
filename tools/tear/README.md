# SourceLab model tests with Tear

These tests supplement the Go, official Lore integration, database matrix,
Vitest and Playwright suites; they do not replace any of them. Tear and Bun
are pinned test dependencies installed in this directory only. Neither is
needed to build or run the production image.

From the repository root with Go, Node and npm available:

```sh
just test      # Go, Tear, frontend and preview tests
just test-tear # Tear only
```

Both recipes install the pinned Tear and Bun into `tools/tear` using the
project lockfile. No global Tear or Bun installation is required. Without
`just`, run `bash scripts/test-tear-mirror.sh` for Tear alone.

The pilot drives the real mirror job store through a Go test subprocess. Each
trial uses a fresh SQLite database, a fixed logical time, and at most two
simultaneous actions. It checks that an available transition completes, that
two workers cannot both complete the same transition, and that the persisted
lease and due state agree with the action. It never connects to a live
instance, mirror destination, or Lore server.

## Replay and regression coverage

If Tear reports a failure, use the replay token printed by the failing run.
Pass its arguments through the repository script so it starts the same Go host:

```sh
bash scripts/test-tear-mirror.sh --test mirror-queue --replay TOKEN --twice
```

Tear replays action rounds, not the Go scheduler or SQLite interleavings.
Confirm a timing-sensitive failure separately before treating it as
reproducible. Once confirmed, add a focused conventional regression test when
it can pin the invariant without relying on timing. Use `--seed` and
`--runs` to explore additional sequences locally.

The pilot covers mirror scheduling, not native repository publishes,
authentication, permission enforcement, or every database engine. Those
interfaces still rely on their existing integration tests. Suitable follow-up
models can use disposable official Lore and authenticated API fixtures to
check branch consistency and ordinary role transitions.
