import { expect, test } from '@playwright/test';

for (const width of [1440, 390]) {
  test(`service account details clear when pagination is denied at ${width}px`, async ({ page }) => {
    test.skip(test.info().project.name === 'api', 'Browser fixture test');
    await page.setViewportSize({ width, height: 850 });
    await page.emulateMedia({ colorScheme: width === 390 ? 'dark' : 'light' });
    await page.route('**/api/v1/auth/me', (route) => route.fulfill({
      json: { user: { id: '00000000-0000-4000-8000-000000000001', username: 'operator', email: 'operator@example.test', is_admin: true } },
    }));
    const id = '00000000-0000-4000-8000-000000000002';
    const repository = '00000000-0000-4000-8000-000000000003';
    let status = 503;
    await page.route('**/api/v1/admin/service-accounts?*', (route) => {
      const query = new URL(route.request().url()).searchParams;
      if (query.has('after')) return route.fulfill({
        status, json: { error: status === 403 ? 'instance administrator access required' : 'temporarily unavailable' },
      });
      return route.fulfill({ json: {
        items: [{ id, repository_id: repository, repository_owner: 'fixture-owner', repository_slug: 'private-fixture', repository_archived: false, name: 'fixture-check', created_at: 1, disabled_at: 0 }],
        next_after: id,
      } });
    });
    await page.goto('/admin/service-accounts');
    const repo = page.getByText('fixture-owner/private-fixture', { exact: true });
    await expect(repo).toBeVisible();
    const more = page.getByRole('button', { name: 'Load more' });
    await more.click();
    await expect(page.getByRole('alert')).toContainText('temporarily unavailable');
    await expect(repo).toBeVisible();
    status = 403;
    await more.click();
    await expect(page.getByRole('alert')).toContainText(/administrator access required/i);
    await expect(repo).toHaveCount(0);
    await expect(page.getByRole('button', { name: 'Add service account' })).toHaveCount(0);
    await expect(more).toHaveCount(0);
  });
}
