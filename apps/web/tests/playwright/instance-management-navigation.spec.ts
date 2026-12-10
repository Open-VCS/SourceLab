import { expect, type Page, test } from '@playwright/test';

const destinations = [
  ['Server settings', 'settings'],
  ['Users', 'users'],
  ['Teams', 'teams'],
  ['Repositories', 'repositories'],
  ['Instance runners', 'runners'],
] as const;

async function fixture(page: Page, isAdmin: boolean) {
  await page.route('**/api/v1/auth/me', (route) => route.fulfill({ json: {
    user: { id: '00000000-0000-4000-8000-000000000001', username: 'operator', email: 'operator@example.test', is_admin: isAdmin },
  } }));
  await page.route('**/api/v1/instance', (route) => route.fulfill({ json: {
    name: 'SourceLab', allow_public_registration: true, default_repository_visibility: 'private',
  } }));
  await page.route('**/api/v1/admin/configuration', (route) => route.fulfill({ json: { revision: 'fixture', settings: [] } }));
  await page.route('**/api/v1/admin/users?*', (route) => route.fulfill({ json: { users: [], total: 0, page: 1, per_page: 25 } }));
  await page.route('**/api/v1/admin/teams?*', (route) => route.fulfill({ json: { items: [], next_after: null } }));
  await page.route('**/api/v1/admin/repositories?*', (route) => route.fulfill({ json: { items: [], next_after: null } }));
  await page.route('**/api/v1/admin/ci-shared-runners', (route) => route.fulfill({ json: [] }));
}

for (const width of [1440, 390]) {
  test(`instance admin can reach and switch between administration pages at ${width}px`, async ({ page }) => {
    await fixture(page, true);
    await page.setViewportSize({ width, height: 850 });
    await page.goto('/');
    await page.getByRole('button', { name: 'Account menu for operator' }).click();
    await page.getByRole('menuitem', { name: 'Server settings', exact: true }).click();
    const navigation = page.getByRole('navigation', { name: 'Instance management' });
    for (const [label, suffix] of destinations) {
      const link = navigation.getByRole('link', { name: label, exact: true });
      await expect(link).toHaveAttribute('href', `/admin/${suffix}`);
      await link.click();
      await expect(page).toHaveURL(new RegExp(`/admin/${suffix}$`));
      await expect(page.getByRole('heading', { level: 1, name: label, exact: true })).toBeVisible();
      await expect(link).toHaveAttribute('aria-current', 'page');
      await expect(navigation.locator('[aria-current=page]')).toHaveCount(1);
      expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
    }
  });
}

test('ordinary accounts neither see the navigation nor load administrative data', async ({ page }) => {
  const requests: string[] = [];
  page.on('request', (request) => {
    const path = new URL(request.url()).pathname;
    if (path.startsWith('/api/v1/admin/')) requests.push(path);
  });
  await fixture(page, false);
  for (const [, suffix] of destinations) {
    await page.goto(`/admin/${suffix}`);
    await expect(page.getByRole('alert')).toContainText(/only (an )?instance administrator/i);
    await expect(page.getByRole('navigation', { name: 'Instance management' })).toHaveCount(0);
  }
  expect(requests).toEqual([]);
});
