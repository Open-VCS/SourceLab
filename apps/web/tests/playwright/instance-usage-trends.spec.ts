import { expect, test } from '@playwright/test';

for (const width of [1440, 390]) {
  test(`production surface: usage trends read recorded access groups at ${width}px`, async ({ page }) => {
    test.skip(test.info().project.name === 'api', 'Browser fixture test');
    await page.setViewportSize({ width, height: 850 });
    await page.emulateMedia({ colorScheme: width === 390 ? 'dark' : 'light' });
    await page.route('**/api/v1/auth/me', (route) => route.fulfill({
      json: { user: { id: '00000000-0000-4000-8000-000000000001', username: 'operator', email: 'operator@example.test', is_admin: true } },
    }));
    await page.route('**/api/v1/admin/usage-trends', (route) => route.fulfill({ json: {
      samples: [
        { sampled_at: '2026-12-09T12:00:00Z', users: 10, repositories: 4, access_groups: 1 },
        { sampled_at: '2026-12-10T12:00:00Z', users: 11, repositories: 5, access_groups: 2 },
        { sampled_at: '2026-12-12T12:00:00Z', users: 12, repositories: 6, access_groups: 3 },
      ],
      retention_days: 365,
    } }));
    await page.goto('/admin/usage-trends');
    const accessGroups = page.getByRole('region', { name: 'Access groups trend' });
    await expect(accessGroups).toContainText('3 at latest sample');
    await expect(accessGroups.locator('polyline')).toHaveCount(1);
    await expect(accessGroups.locator('.sample-dot')).toHaveCount(1);
    await page.getByText('Exact daily counts', { exact: true }).click();
    const row = page.getByRole('table', { name: 'Recorded counts, newest first (UTC)' }).locator('tbody > tr').first();
    expect(await row.getByRole('cell').allTextContents()).toEqual(['12', '6', '3']);
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
  });
}
