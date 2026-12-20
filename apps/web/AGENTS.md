## OVERVIEW

SvelteKit 3 frontend with Svelte 5 runes. It is built as static assets and
served by the Go backend from the same origin. Keep the UI thin: route
components render state, while `src/lib/` owns contracts and reusable behavior.
Read `src/lib/api/AGENTS.md` before changing API transport, schemas, or
mutations.

## ROUTES

- `src/routes/+layout.svelte` — shared header/footer shell, skip link, and CSS.
- `src/routes/+page.svelte` — public landing page.
- `src/routes/explore/+page.svelte` — authenticated repository directory
  backed by `/api/v1/user/repos` with client-side filtering.
- `src/routes/sign-in/+page.svelte`, `register/+page.svelte` — auth forms.
- `src/routes/device/+page.svelte` — signed-in approval for RFC 8628 device
  logins, backed by `/api/v1/auth/device` and its approve/deny actions.
- `src/routes/[username]/[reponame]/+layout.svelte` owns the repository shell,
  breadcrumb, responsive sidebar and shared repository requests. New repository
  routes inherit it; do not render a second repository navigation or shell.
- `src/routes/[username]/[reponame]/+page.svelte` — repository code view;
  `/sourcelab/sourcelab` resolves through this dynamic route.
- `src/routes/[username]/[reponame]/issues/+page.svelte` — repository issue
  list backed by the repository issues API.
- `src/routes/[username]/[reponame]/issues/new/+page.svelte` — authenticated
  issue creation form; requires `can_create_issue` from the permissions API.
- `src/routes/[username]/[reponame]/issues/[issue_id]/+page.svelte` — public
  issue detail with authenticated comments, close, and reopen actions.

## API AND AUTH BOUNDARY

- `src/lib/api/` owns transport, response schemas, and API errors; its child
  guide defines the shared boundary.
- `src/lib/api/client.ts` owns health/readiness transport (`/health`, `/ready`).
- `src/lib/api/auth.ts` owns auth requests (`/api/v1/auth/*`) and auth actions;
  mutation safety includes CSRF and same-origin credentials.
- Every external payload is `unknown` until validated with Zod 4 at the API
  boundary; components consume typed results only.
- `src/lib/auth.svelte.ts` owns module-level Svelte 5 rune auth state.

## REPOSITORIES AND COMPONENTS

- `src/lib/dashboard/` owns dashboard-only live-data formatting and
  repository lookup helpers; do not add fixture data there.
- `src/lib/repositories/` owns readonly models and pure search/filter/sort
  helpers; centralized showcase fixtures stay separate from production data.
- `src/lib/components/` contains shared chrome and icon primitives. Keep
  page-specific presentation in its route.

## CONVENTIONS

- Svelte 5 runes only; do not introduce legacy stores or component syntax.
- Strict TypeScript: preserve inference, use `type` imports, and never add
  `any` or loose JSON shapes.
- Browser fetches should go through `src/lib/api/`; never call backend
  endpoints directly from components.
- Keep `kit.paths.relative: true` for Go serving. Biome 2 owns formatting
  and linting: two spaces, single quotes, semicolons.

## TEST LAYERS

- `npm run check` runs Svelte sync and `svelte-check`; `npm run lint` runs Biome.
- `npm run test` runs Vitest unit/component/contract tests.
- `vitest.api.config.ts` runs the Go API contract layer; Playwright covers
  the preview and API smoke path. `scripts/run-api-e2e.mjs` orchestrates
  those layers.
- To see the frontend UI, start the dev server (`npm run dev`) at
  `http://127.0.0.1:5173`; the Playwright `preview` project starts its own Vite
  server at `http://127.0.0.1:4173`.
