## OVERVIEW
SvelteKit 2 frontend with Svelte 5 runes. It is built as static assets and served by Actix from the same origin.
Keep the UI thin: route components render state, `src/lib/` owns contracts and reusable behavior.

## ROUTES
- `src/routes/+layout.svelte` — shared header/footer shell, skip link, and global CSS import.
- `src/routes/+page.svelte` — public landing page.
- `src/routes/explore/+page.svelte` — interim repository-discovery placeholder.
- `src/routes/sign-in/+page.svelte`, `register/+page.svelte` — auth forms.
- `src/routes/sourcelab/sourcelab/+page.svelte` — current repository destination placeholder.

## API AND AUTH BOUNDARY
- `src/lib/api/client.ts` owns health/readiness transport (`/health`, `/ready`).
- `src/lib/api/auth.ts` owns auth requests (`/api/v1/auth/*`), same-origin credentials, CSRF logout, and Zod parsing.
- `src/lib/api/health.ts` contains health/readiness schemas and parsers.
- Every external payload is `unknown` until validated with Zod 4 at the API boundary; components consume typed results only.
- `src/lib/auth.svelte.ts` is the module-level Svelte 5 rune state: `loading`, `authenticated`, or `anonymous`, plus user/error and login/register/logout actions.

## REPOSITORIES AND FIXTURES
- `src/lib/repositories/model.ts` defines readonly repository, revision, tree, count, filter, and sort types.
- `src/lib/repositories/query.ts` provides pure, non-mutating search/filter/sort functions.
- `src/lib/repositories/showcase.ts` is the centralized frozen showcase fixture; it has no production route consumer yet.

## COMPONENTS AND ICONS
- `src/lib/components/` contains shared `AppHeader`, `AppFooter`, and `Icon` components.
- `Icon.svelte` accepts the typed `IconName` union and optional accessible label; extend the icon map/type together.
- Keep page-specific presentation in its route; keep shared chrome and reusable visual primitives in `src/lib/components/`.

## CONVENTIONS
- Svelte 5 runes only; do not introduce legacy stores or legacy component syntax.
- Strict TypeScript: preserve inference, use `type` imports, and never add `any` or loose JSON shapes.
- Browser fetches go through `src/lib/api/`; never call backend endpoints directly from components.
- Static adapter requires `kit.paths.relative: true`; retain relative assets and route assumptions for Actix serving.
- Biome 2 owns formatting/linting: 2 spaces, single quotes, semicolons; do not add ESLint/Prettier rules.

## SCRIPTS AND TEST LAYERS
- `npm run check` runs Svelte sync and `svelte-check`; `npm run lint` runs Biome over source, tests, scripts, and configs.
- `npm run test` uses `vitest.config.ts`: jsdom, `tests/**/*.test.ts` (unit/component/contract behavior).
- `vitest.actix.config.ts` runs `tests/actix-api.integration.ts` in Node with a 10s timeout.
- `playwright.config.ts` runs `tests/playwright`: preview project builds/serves the static app; `actix` targets port 18080.
- `scripts/run-actix-e2e.mjs` boots Actix, runs the Actix Vitest contract layer, then the Actix Playwright smoke layer.
- Other Node scripts: `check-source-size.mjs` enforces source budgets; `lighthouse-median.mjs` measures preview performance.
