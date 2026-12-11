import { expect, test } from '@playwright/test';

for (const [width, colorScheme] of [[1440, 'light'], [390, 'dark']] as const) {
  test(`repository creation explains restricted public visibility at ${width}px`, async ({ browser, baseURL }, info) => {
    test.skip(info.project.name !== 'preview', 'This exercises the published UI contract.');
    const context = await browser.newContext({ baseURL, viewport: { width, height: 900 }, colorScheme });
    const page = await context.newPage();
    try {
      await page.route('**/api/v1/auth/me', (route) => route.fulfill({ json: {
        user: { id: '00000000-0000-4000-8000-000000000001', username: 'ordinary', email: 'ordinary@example.test', is_admin: false },
      } }));
      await page.route('**/api/v1/instance', (route) => route.fulfill({ json: {
        name: 'Example Forge', allow_public_registration: true, default_repository_visibility: 'public',
        allow_user_public_visibility: false,
      } }));
      await page.route('**/api/v1/user/repository-destinations', (route) => route.fulfill({ json: [{
        id: '00000000-0000-4000-8000-000000000002',
        organisation_id: '00000000-0000-4000-8000-000000000003',
        name: 'Default Project', organisation_name: 'Ordinary', organisation_slug: 'ordinary',
        personal_default: true, slug: 'default', created_at: '2026-01-01T00:00:00Z',
      }] }));
      await page.goto('/repositories/new');
      const visibility = page.getByRole('combobox', { name: 'Repository visibility' });
      await expect(visibility).toHaveValue('private');
      await expect(visibility).toHaveAccessibleDescription(/Only instance administrators/);
      await expect(visibility.getByRole('option', { name: 'Public', exact: true })).toHaveJSProperty('disabled', true);
      const name = page.getByRole('textbox', { name: /^Repository name/ });
      const create = page.getByRole('button', { name: 'Create repository', exact: true });
      await name.fill('ordinary-repository');
      await expect(create).toBeEnabled();
      await name.fill('.sourcelab');
      await expect(visibility).toHaveValue('public');
      await expect(create).toBeDisabled();
      await name.fill('.sourcelab-private');
      await expect(visibility).toHaveValue('private');
      await expect(create).toBeEnabled();
      expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
    } finally {
      await context.close();
    }
  });
}
