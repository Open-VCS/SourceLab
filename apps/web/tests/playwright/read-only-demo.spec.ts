import { expect, test } from './fixture';

for (const width of [390, 1440]) {
  test(`production surface shows read-only mode and hides registration at ${width}px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 820 });
    await page.route('**/api/v1/instance', (route) => route.fulfill({ json: {
      name: 'SourceLab Demo',
      read_only: true,
      minimum_password_length: 12,
      allow_public_registration: false,
      allow_invitation_registration: false,
      default_repository_visibility: 'private',
    } }));
    await page.goto('/sign-in');
    await expect(page.getByRole('status').filter({ hasText: 'Read-only mode.' })).toBeVisible();
    await expect(page.getByRole('link', { name: /register|sign up/i })).toHaveCount(0);
    await expect(page.getByRole('button', { name: /sign in/i })).toBeVisible();
  });
}
