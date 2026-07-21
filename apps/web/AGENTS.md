## OVERVIEW
SvelteKit 5 frontend for SourceLab; strict TypeScript, rune-based Svelte, API-backed health/status UI.

## WHERE TO LOOK
- `src/routes/+page.svelte` — main landing page; health status display.
- `src/routes/+layout.svelte` — app shell, shared chrome, global wiring.
- `src/routes/+layout.ts` — route data/loading for app-wide needs.
- `src/lib/api/client.ts` — fetch wrapper; `fetchHealth`, `fetchReadiness`.
- `src/lib/api/health.ts` — Zod 4 response schemas and parsing.
- `src/app.css` — global styling tokens and base layout rules.
- `tests/` — Vitest specs for client, schema, and route behavior.
- `vite.config.ts` — dev proxy `/api` → `localhost:8080`.
- `svelte.config.js` — static adapter + relative paths for Actix-served assets.

## CONVENTIONS
- Svelte 5 runes only; avoid legacy store patterns unless wrapping external APIs.
- TypeScript strict; preserve inferred types, no `any`, no loose JSON shapes.
- Zod 4 validates every API payload before UI use; parse at boundary, not in components.
- Browser fetches go through `src/lib/api/client.ts`; keep transport logic centralized.
- Static build must remain path-relative; no absolute asset or route assumptions.
- Vitest for unit tests; keep tests under `apps/web/tests/` and near the behavior.
- Biome 2 formatting style: 2 spaces, single quotes, semicolons always.

## ANTI-PATTERNS
- Do not call backend endpoints directly from Svelte components.
- Do not bypass Zod and trust raw `fetch()` JSON.
- Do not hardcode `/`-absolute asset paths or Vite dev-only URLs into production code.
- Do not mix legacy Svelte syntax with rune-based components.
- Do not move API contract logic into route files when `src/lib/api/` fits.
- Do not add ESLint/Prettier config or style rules; Biome owns formatting here.
