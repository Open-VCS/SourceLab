# Frontend API guide

## SCOPE

`src/lib/api/` is the frontend's transport and contract boundary. Keep route
components focused on rendering and state transitions; they should not know
HTTP parsing or backend response details.

## INPUTS AND RESPONSES

- Treat every fetch result as `unknown` until a Zod 4 schema validates it.
  Export typed parsers or client functions so consumers receive validated data,
  never loose JSON shapes or `any`.
- Use the shared `request.ts` `requestJson` boundary for browser requests. It
  uses same-origin credentials, normalizes the JSON error envelope, and handles
  `204 No Content` without attempting to parse a body.
- Keep error behavior consistent: preserve the server's `{ error: string }`
  envelope when present and provide a status-based fallback for malformed or
  empty error bodies.

## TRANSPORT AND MUTATIONS

- Requests must remain same-origin and use centralized transport rather than
  ad hoc component `fetch` calls. Add endpoint functions beside their schemas.
- Mutating requests must include the CSRF protection expected by the server;
  preserve same-origin credentials and do not introduce spoofable identity
  headers.
- Handle successful `204` responses as no-content results. Do not call
  `response.json()` on them.

## WORKFLOW

- Keep API schemas aligned with server DTOs, status codes, and the error
  envelope; update contract tests when the boundary changes.
- Preserve strict TypeScript, `type` imports, Svelte 5 rune consumers, and
  Biome formatting. Do not expose transport-specific response objects to UI
  components when a domain-shaped result is sufficient.
