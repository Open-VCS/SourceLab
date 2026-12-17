import { expect, test } from './fixture';

const user = { id: '00000000-0000-4000-8000-000000000071', username: 'operator', email: 'operator@example.test' };
const repo = {
  id: '00000000-0000-4000-8000-000000000072', project_id: '00000000-0000-4000-8000-000000000073',
  owner: user.username, slug: 'renderer', description: '', visibility: 'private', archived: false,
  issues_enabled: true, pulls_enabled: true, provisioning_state: 'active', created_at: '2026-12-01T00:00:00Z',
  lore_remote_name: "operator/renderer", lore_remote_url: null,
};
const root = '/operator/renderer';
const api = `**/api/v1/repos/${repo.id}`;
const observed = new Date('2026-12-17T10:20:00Z');
const day = 86_400_000;

for (const width of [1440, 320]) {
  test(`repository activity shows retained counts and clears them after denial at ${width}px`, async ({ page }, info) => {
    test.skip(info.project.name !== 'preview', 'Browser fixture test');
    await page.setViewportSize({ width, height: 860 });
    await page.emulateMedia({ colorScheme: width === 320 ? 'dark' : 'light' });
    await page.route('**/api/v1/auth/me', (route) => route.fulfill({ json: { user } }));
    await page.route('**/api/v1/repos/by-path/operator/renderer', (route) => route.fulfill({ json: repo }));
    await page.route(`${api}/permissions`, (route) => route.fulfill({ json: {
      can_view: true, can_admin: true, can_write: true, can_create_issue: true,
      archived: false, issues_enabled: true, pulls_enabled: true,
    } }));
    await page.route(`${api}/open-counts`, (route) => route.fulfill({ json: { open_issues: 0, open_pull_requests: 0 } }));
    let requests = 0;
    await page.route(`${api}/activity`, (route) => {
      expect(route.request().method()).toBe('GET');
      requests++;
      if (requests === 2) return route.fulfill({ status: 503, json: { error: 'Activity unavailable. Try again shortly.' } });
      if (requests === 4) return route.fulfill({ status: 404, json: { error: 'repository not found' } });
      return route.fulfill({ json: {
        observed_at: observed.toISOString(),
        days: Array.from({ length: 30 }, (_, index) => ({
          date: new Date(observed.valueOf() - (29 - index) * day).toISOString().slice(0, 10),
          web_commits: requests === 1 && index === 29 ? 2 : 0,
          issues_opened: requests === 1 && index === 24 ? 1 : 0,
          pulls_opened: requests === 1 ? 0 : null,
        })),
      } });
    });
    const storageRequests: string[] = [];
    page.on('request', (request) => {
      if (new URL(request.url()).pathname.endsWith('/usage')) storageRequests.push(request.url());
    });
    await page.goto(`${root}/activity`);
    await expect(page.getByRole('heading', { name: 'Repository activity' })).toBeVisible();
    await expect(page.getByRole('region', { name: 'Recorded web commits trend' })).toContainText('2 today (UTC)');
    if (width === 320) await page.getByRole('button', { name: 'Repository menu, current section: Activity' }).press('Enter');
    await expect(page.getByRole('link', { name: 'Activity', exact: true })).toHaveAttribute('aria-current', 'page');
    if (width === 320) await page.getByRole('button', { name: 'Repository menu, current section: Activity' }).press('Escape');
    const exact = page.getByText('Exact daily counts', { exact: true });
    await exact.press('Enter');
    const table = page.getByRole('table', { name: 'Recorded contributions, newest first (UTC)' });
    const dates = table.locator('tbody > tr');
    await expect(table.getByRole('columnheader', { name: 'Recorded web commits' })).toHaveText('Web');
    await expect(table.getByRole('columnheader', { name: 'Issues opened' })).toHaveText('Issues');
    await expect(table.getByRole('columnheader', { name: 'Pull requests opened' })).toHaveText('PRs');
    await expect(dates).toHaveCount(30);
    expect(await dates.first().getByRole('cell').allTextContents()).toEqual(['2', '0', '0']);
    expect(await dates.nth(5).getByRole('cell').allTextContents()).toEqual(['0', '1', '0']);
    expect(await dates.nth(1).getByRole('cell').allTextContents()).toEqual(['0', '0', '0']);
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);

    const refresh = page.getByRole('button', { name: 'Refresh activity' });
    await refresh.press('Enter');
    await expect(page.getByRole('alert')).toContainText('Activity unavailable');
    await expect(refresh).toBeFocused();
    await expect(table).toHaveCount(0);
    await refresh.press('Enter');
    await expect(page.getByText('No recorded contributions in this period.')).toBeVisible();
    await expect(page.getByText(/Pull request activity is unavailable/)).toBeVisible();
    await exact.press('Enter');
    await expect(table.getByRole('columnheader', { name: 'Pull requests opened' })).toHaveCount(0);
    expect(await dates.first().getByRole('cell').allTextContents()).toEqual(['0', '0']);

    await refresh.press('Enter');
    await expect(page.getByRole('alert')).toContainText('repository not found');
    await expect(exact).toHaveCount(0);
    await expect(page.getByRole('region', { name: 'Recorded web commits trend' })).toHaveCount(0);
    expect(storageRequests).toEqual([]);
    expect(requests).toBe(4);
  });
}
