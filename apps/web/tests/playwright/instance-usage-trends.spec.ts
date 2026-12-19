import { expect, test } from './fixture';

for (const width of [1440, 390]) {
  test(`production surface: usage trends refresh, recover and respect access at ${width}px`, async ({ page }) => {
    test.skip(test.info().project.name === 'api', 'Browser fixture test');
    await page.setViewportSize({ width, height: 850 });
    await page.emulateMedia({ colorScheme: width === 390 ? 'dark' : 'light' });
    await page.route('**/api/v1/auth/me', (route) => route.fulfill({
      json: { user: { id: '00000000-0000-4000-8000-000000000001', username: 'operator', email: 'operator@example.test', is_admin: true } },
    }));
    let requests = 0;
    const lastSample = '2026-12-12T23:59:00Z';
    const checked = '2026-12-13T00:01:00Z';
    const nextCheck = '2026-12-13T20:00:00Z';
    await page.route('**/api/v1/admin/usage-trends', (route) => {
      requests++;
      if (requests === 1) return route.fulfill({ json: { samples: [], retention_days: 365 } });
      if (requests === 3) return route.fulfill({ status: 503, json: { error: 'Trends temporarily unavailable' } });
      if (requests === 5) return route.fulfill({ status: 403, json: { error: 'Administrator access required' } });
      if (requests === 7) return route.fulfill({ status: 401 });
      const current = requests >= 4;
      return route.fulfill({
        json: {
          observed_at: current ? nextCheck : checked,
          samples: [
            { sampled_at: '2026-12-09T12:00:00Z', users: 10, repositories: 4, access_groups: 1 },
            { sampled_at: '2026-12-10T12:00:00Z', users: 11, repositories: 5, access_groups: 2 },
            { sampled_at: lastSample, users: 12, repositories: 6, access_groups: 3 },
            ...(current ? [{ sampled_at: checked, users: 12, repositories: 6, access_groups: 0 }] : []),
          ],
          retention_days: 365,
        },
      });
    });
    await page.goto('/admin/usage-trends');
    await expect(page.getByRole('heading', { name: 'No daily samples yet' })).toBeVisible();
    const lastChecked = page.getByText(/Last checked:/).locator('time');
    // Older servers may omit observed_at. Never substitute the client clock.
    await expect(lastChecked).toHaveCount(0);
    const refresh = page.getByRole('button', { name: 'Refresh trends' });
    await expect(refresh).toBeVisible({ timeout: 2500 });
    await refresh.click();
    const accessGroups = page.getByRole('region', { name: 'Access groups trend' });
    await expect(accessGroups).toContainText('3 at latest sample');
    await expect(accessGroups.locator('polyline')).toHaveCount(1);
    await expect(accessGroups.locator('.sample-dot')).toHaveCount(1);
    const latest = page.getByText(/Latest sample:/).locator('time');
    const missing = page.getByText(/No daily sample for/);
    await expect(latest).toHaveAttribute('datetime', lastSample);
    await expect(lastChecked).toHaveAttribute('datetime', checked);
    await expect(missing).toContainText('2026-12-13');
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
    await page.getByText('Exact daily counts', { exact: true }).click();
    const row = page.getByRole('table', { name: 'Recorded counts, newest first (UTC)' }).locator('tbody > tr').first();
    expect(await row.getByRole('cell').allTextContents()).toEqual(['12', '6', '3']);
    await refresh.click();
    await expect(page.getByRole('alert')).toContainText('Trends temporarily unavailable');
    await expect(page.getByRole('alert')).toContainText('Showing the last successful results');
    await expect(latest).toHaveAttribute('datetime', lastSample);
    await expect(lastChecked).toHaveAttribute('datetime', checked);
    await expect(missing).toBeVisible();
    await expect(row).toBeVisible();
    await refresh.click();
    await expect(page.getByRole('alert')).toHaveCount(0);
    await expect(refresh).toBeEnabled();
    await expect(row).toBeVisible();
    await expect(latest).toHaveAttribute('datetime', checked);
    await expect(lastChecked).toHaveAttribute('datetime', nextCheck);
    await expect(missing).toHaveCount(0);
    await expect(accessGroups).toContainText('0 at latest sample');
    expect(requests).toBe(4);
    await refresh.click();
    await expect(page.getByRole('alert')).toContainText('Administrator access required');
    await expect(row).toHaveCount(0);
    await expect(latest).toHaveCount(0);
    await expect(lastChecked).toHaveCount(0);
    await expect(accessGroups).toHaveCount(0);
    await page.getByRole('button', { name: 'Try again' }).click();
    await expect(accessGroups).toBeVisible();
    await refresh.click();
    await expect(page.getByRole('alert')).toContainText('Administrator access required');
    await expect(page.locator('.usage-trends time')).toHaveCount(0);
    await expect(accessGroups).toHaveCount(0);
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
  });
}
