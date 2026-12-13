import { expect, test } from '@playwright/test';

for (const width of [1440, 390]) {
  test(`production surface: usage trends refresh, recover and respect access at ${width}px`, async ({ page }) => {
    test.skip(test.info().project.name === 'api', 'Browser fixture test');
    await page.setViewportSize({ width, height: 850 });
    await page.emulateMedia({ colorScheme: width === 390 ? 'dark' : 'light' });
    await page.route('**/api/v1/auth/me', (route) => route.fulfill({
      json: { user: { id: '00000000-0000-4000-8000-000000000001', username: 'operator', email: 'operator@example.test', is_admin: true } },
    }));
    let requests = 0;
    await page.route('**/api/v1/admin/usage-trends', (route) => {
      requests++;
      if (requests === 1) return route.fulfill({ json: { samples: [], retention_days: 365 } });
      if (requests === 3) return route.fulfill({ status: 503, json: { error: 'Trends temporarily unavailable' } });
      if (requests === 5) return route.fulfill({ status: 403, json: { error: 'Administrator access required' } });
      return route.fulfill({
        json: {
          samples: [
            { sampled_at: '2026-12-09T12:00:00Z', users: 10, repositories: 4, access_groups: 1 },
            { sampled_at: '2026-12-10T12:00:00Z', users: 11, repositories: 5, access_groups: 2 },
            { sampled_at: '2026-12-12T12:00:00Z', users: 12, repositories: 6, access_groups: 3 },
          ],
          retention_days: 365,
        },
      });
    });
    await page.goto('/admin/usage-trends');
    await expect(page.getByRole('heading', { name: 'No daily samples yet' })).toBeVisible();
    const refresh = page.getByRole('button', { name: 'Refresh trends' });
    await expect(refresh).toBeVisible({ timeout: 2500 });
    await refresh.click();
    const accessGroups = page.getByRole('region', { name: 'Access groups trend' });
    await expect(accessGroups).toContainText('3 at latest sample');
    await expect(accessGroups.locator('polyline')).toHaveCount(1);
    await expect(accessGroups.locator('.sample-dot')).toHaveCount(1);
    await page.getByText('Exact daily counts', { exact: true }).click();
    const row = page.getByRole('table', { name: 'Recorded counts, newest first (UTC)' }).locator('tbody > tr').first();
    expect(await row.getByRole('cell').allTextContents()).toEqual(['12', '6', '3']);
    await refresh.click();
    await expect(page.getByRole('alert')).toContainText('Trends temporarily unavailable');
    await expect(row).toBeVisible();
    await refresh.click();
    await expect(page.getByRole('alert')).toHaveCount(0);
    await expect(refresh).toBeEnabled();
    await expect(row).toBeVisible();
    expect(requests).toBe(4);
    await refresh.click();
    await expect(page.getByRole('alert')).toContainText('Administrator access required');
    await expect(row).toHaveCount(0);
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
  });
}
