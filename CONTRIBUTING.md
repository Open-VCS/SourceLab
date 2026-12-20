# Contributing to SourceLab

Search [GitHub Issues](https://github.com/Open-VCS/SourceLab/issues) before opening an issue. For bugs, include the SourceLab and Lore versions, installation method, steps to reproduce, expected result and actual result. Remove credentials and private repository details from logs and screenshots. For feature requests, describe the workflow and what gets in the way.

Documentation fixes do not require a full development environment. Check relative links and preview the rendered Markdown. For code changes, include a focused test where possible and keep the official Lore binaries unmodified.

## Local development

Install Go, Node.js, `just` and the [pinned version](config/lore.version) of the [official Lore release](https://github.com/EpicGames/lore/releases), including the matching `loreserver`. From the project root, run:

```sh
npm --prefix apps/web ci
just dev
```

Use `SOURCELAB_LORE_BIN` and `SOURCELAB_LORE_SERVER_BINARY` if the binaries are not on `PATH`.
Set `SOURCELAB_TEST_LORE` and `SOURCELAB_TEST_LORESERVER` for tests that use actual
native clients and server binaries. See the [deployment guide](Docs/DEPLOYMENT.md)
for source builds and verification.

Open `http://127.0.0.1:5173` for the Vite frontend. `just dev` starts both
servers, even when `SOURCELAB_API_BIND` sets a different backend port. If you
start Vite and the backend separately, set `SOURCELAB_API_PORT` for Vite and
`SOURCELAB_PUBLIC_URL=http://127.0.0.1:5173` for the local backend. An explicit
`SOURCELAB_ALLOWED_ORIGINS` (or `security.allowed_origins` in TOML) replaces the
public URL fallback. It must contain the exact frontend origin. Restart the
backend after changing it. Do not add a development origin to production.

## Tests and fixtures

Run `just test` for the test suites and `just lint` for static checks, including `go vet ./...`.

Playwright starts and stops its own
Vite server and does not require a running backend. Install Playwright Chromium
from `apps/web` with `npx playwright install chromium` and prepare the pinned Rust
toolchain with `rustup toolchain install 1.91.1 --profile minimal --target wasm32-unknown-unknown`.
The tests build Unreal WASM and fetch checksum-pinned fixtures into
`${XDG_CACHE_HOME:-$HOME/.cache}/sourcelab/unreal-test-fixtures`. Later runs verify
and reuse that cache. CI and offline setups can supply the absolute path to a
prepared fixture directory using `SOURCELAB_TEST_UNREAL_FIXTURES`.

### Reading the results

The summary reports passed, failed and skipped outcomes for each suite. Go
counts named tests and subtests, not packages. Tear counts executed trials;
known-bug masks count as skipped. Vitest includes to-do cases in skipped,
and Playwright counts each case once across retries. If a runner cannot
produce a report, its counts are unavailable rather than zero.

## Submit a pull request

Open a focused pull request against `main`. Link the issue, explain what changed and list the checks you ran, including anything skipped. For native authentication or repository changes, follow the [native release rehearsal](Docs/NATIVE_RELEASE_REHEARSAL.md). CLI-only tests do not establish client and server compatibility.
