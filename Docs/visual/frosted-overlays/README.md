# Frosted overlay browser tests

The before revision (`dad2728`, including PR #24) had no light theme. At 360px,
the browser measured 436px of page width; the account menu was at the edge
and the navigation toggle fell outside the viewport. The after revision
measures 360px of page width and leaves a gutter around the overlay. The panel also visibly softens background shapes rather than hiding them.

From `apps/web`, run `npx playwright install chromium` and then
`npx playwright test --project=preview tests/playwright/frosted-overlays.spec.ts`.
Set `VERSIONLAB_GLASS_CAPTURE` to a local output directory to save the dashboard
captures. The test also compares rendered pixels with blur disabled and
with an opaque fill, and checks the create menu, mobile navigation, clone
popover, and repository settings dialog for overflow.
