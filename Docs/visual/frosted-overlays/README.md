# Frosted overlay browser evidence

These are Chromium captures of SourceLab’s actual signed-in `/dashboard` with
its account menu open. Both revisions use the same example account and API
responses; none of the screenshots contain credentials or production data.
The images are full viewport captures, converted to WebP for review.

| Viewport | Dev before | After (dark) | After (light) |
| --- | --- | --- | --- |
| 360 × 780 | [Before](before-dark-360.webp) | [Dark](after-dark-360.webp) | [Light](after-light-360.webp) |
| 1280 × 840 | [Before](before-dark-1280.webp) | [Dark](after-dark-1280.webp) | [Light](after-light-1280.webp) |

The before revision (`dad2728`, including PR #24) had no light theme. At 360px,
the browser measured 436px of page width; the account menu was at the edge
and the navigation toggle fell outside the viewport. The after revision
measures 360px of page width and leaves a gutter around the overlay. Look
at the Home row on mobile and the readiness card on desktop: their shapes
are visible through the panel, with diffused rather than sharp edges.

From `apps/web`, run `npx playwright install chromium` and then
`npx playwright test --project=preview tests/playwright/frosted-overlays.spec.ts`.
Set `SOURCELAB_GLASS_CAPTURE` to a local output directory to save the dashboard
captures. The test also compares rendered pixels with blur disabled and
with an opaque fill, and checks the create menu, mobile navigation, clone
popover, and repository settings dialog for overflow.
