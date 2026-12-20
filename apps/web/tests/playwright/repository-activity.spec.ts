import { expect, test, type Page } from './fixture';

const user = { id: '00000000-0000-4000-8000-000000000071', username: 'operator', email: 'operator@example.test' };
const repo = {
  id: '00000000-0000-4000-8000-000000000072', project_id: '00000000-0000-4000-8000-000000000073',
  owner: user.username, slug: 'renderer', description: '', visibility: 'private', archived: false,
  issues_enabled: true, pulls_enabled: true, provisioning_state: 'active', created_at: '2026-12-01T00:00:00Z',
  lore_remote_name: 'operator/renderer', lore_remote_url: null,
};
const root = '/operator/renderer';
const api = `**/api/v1/repos/${repo.id}`;
const observed = new Date('2026-12-17T10:20:00Z');
const oneDay = 86_400_000;
const pollInterval = 4_000;
const waitingForCollection = 'Waiting for Lore commit activity…';
const collectionNeedsRefresh = 'Commit activity is not ready yet. Use Refresh activity to check again.';
const contributors = [
  { kind: 'verified', label: 'Alice', count: 4 },
  { kind: 'unknown', label: 'Unknown', count: 2 },
  { kind: 'recorded', label: 'Long-Recorded-Studio-Name-Without-Spaces-Across-Multiple-Teams', count: 1 },
];

type State = 'collecting' | 'observed' | 'incomplete' | 'unavailable';

function activity({
  state = 'observed', commits = 7, issues = 1, pulls = 0, people = contributors,
}: { state?: State; commits?: number; issues?: number; pulls?: number | null; people?: typeof contributors } = {}) {
  return {
    observed_at: observed.toISOString(),
    commit_activity: {
      state,
      checked_at: state === 'collecting' ? null : observed.toISOString(),
      branch_count: state === 'observed' ? (commits > 0 ? 3 : 0) : null,
      contributors: state === 'observed' ? people : [],
    },
    days: Array.from({ length: 30 }, (_, index) => ({
      date: new Date(observed.valueOf() - (29 - index) * oneDay).toISOString().slice(0, 10),
      commits: state === 'observed' ? (index === 29 ? commits : 0) : null,
      web_commits: index === 29 ? 91 : 0, // Deliberately different; never show this as the all-source total.
      issues_opened: index === 24 ? issues : 0,
      pulls_opened: pulls,
    })),
  };
}

async function stubRepository(page: Page) {
  await page.route('**/api/v1/auth/me', (route) => route.fulfill({ json: { user } }));
  await page.route('**/api/v1/repos/by-path/operator/renderer', (route) => route.fulfill({ json: repo }));
  await page.route(`${api}/permissions`, (route) => route.fulfill({ json: {
    can_view: true, can_admin: true, can_write: true, can_create_issue: true,
    archived: false, issues_enabled: true, pulls_enabled: true,
  } }));
  await page.route(`${api}/open-counts`, (route) => route.fulfill({ json: { open_issues: 0, open_pull_requests: 0 } }));
}

function activityCheckStamp(request: number) {
  return new Date(observed.valueOf() + request * 1_000).toISOString();
}

function exactCounts(page: Page) {
  return page.getByRole('table', { name: 'Recorded contributions, newest first (UTC)' });
}

for (const width of [1440, 320]) {
  test(`production surface: repository activity shows Lore counts, contributors and restricted recovery at ${width}px`, async ({ page }, info) => {
    test.skip(info.project.name !== 'preview', 'Browser fixture test');
    await page.setViewportSize({ width, height: 860 });
    await page.emulateMedia({ colorScheme: width === 320 ? 'dark' : 'light' });
    await stubRepository(page);
    let requests = 0;
    await page.route(`${api}/activity`, (route) => {
      expect(route.request().method()).toBe('GET');
      requests++;
      if (requests === 2) return route.fulfill({ status: 503, json: { error: 'Activity unavailable. Try again shortly.' } });
      if (requests === 4) return route.fulfill({ status: 404, json: { error: 'repository not found' } });
      return route.fulfill({ json: requests === 1 ? activity() : activity({ commits: 0, issues: 0, pulls: null, people: [] }) });
    });
    const storageRequests: string[] = [];
    page.on('request', (request) => {
      if (new URL(request.url()).pathname.endsWith('/usage')) storageRequests.push(request.url());
    });
    await page.goto(`${root}/activity`);
    await expect(page.getByRole('heading', { name: 'Repository activity' })).toBeVisible();
    const summary = page.getByRole('region', { name: 'Lore commit activity' });
    await expect(summary).toContainText('7 commits in this period.');
    await expect(summary).toContainText('Lore reported 3 active branches.');
    await expect(summary.locator('time')).toHaveAttribute('datetime', observed.toISOString());
    await expect(page.getByRole('region', { name: 'Commits trend' })).toContainText('7 today (UTC)');
    await expect(page.getByRole('region', { name: 'Recorded web commits trend' })).toHaveCount(0);

    const authors = page.getByRole('table', { name: 'Commit contributors, most commits first' });
    const authorRows = authors.locator('tbody tr');
    await expect(authorRows).toHaveCount(3);
    await expect(authorRows.nth(0)).toContainText('Alice');
    await expect(authorRows.nth(0)).toContainText('Verified web account');
    await expect(authorRows.nth(0).getByRole('cell')).toHaveText('4');
    await expect(authorRows.nth(1)).toContainText('Unknown');
    await expect(authorRows.nth(1).getByRole('cell')).toHaveText('2');
    await expect(authorRows.nth(2)).toContainText(contributors[2]?.label ?? 'Recorded Studio');
    await expect(authorRows.nth(2)).toContainText('Recorded identity (unverified)');
    await expect(authorRows.nth(2).getByRole('cell')).toHaveText('1');
    await expect(authors.getByRole('link')).toHaveCount(0);

    if (width === 320) await page.getByRole('button', { name: 'Repository menu, current section: Activity' }).press('Enter');
    await expect(page.getByRole('link', { name: 'Activity', exact: true })).toHaveAttribute('aria-current', 'page');
    if (width === 320) await page.getByRole('button', { name: 'Repository menu, current section: Activity' }).press('Escape');
    const exact = page.getByText('Exact daily counts', { exact: true });
    await exact.press('Enter');
    const table = exactCounts(page);
    const dates = table.locator('tbody > tr');
    await expect(table.getByRole('columnheader', { name: 'Commits' })).toHaveText('Commits');
    await expect(table.getByRole('columnheader', { name: 'Issues opened' })).toHaveText('Issues');
    await expect(table.getByRole('columnheader', { name: 'Pull requests opened' })).toHaveText('PRs');
    await expect(dates).toHaveCount(30);
    await expect(dates.first().getByRole('cell')).toHaveText(['7', '0', '0']);
    await expect(dates.nth(5).getByRole('cell')).toHaveText(['0', '1', '0']);
    await expect(dates.nth(1).getByRole('cell')).toHaveText(['0', '0', '0']);
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);

    const refresh = page.getByRole('button', { name: 'Refresh activity' });
    await refresh.press('Enter');
    await expect(page.getByRole('alert')).toContainText('Activity unavailable');
    await expect(refresh).toBeFocused();
    await expect(table).toHaveCount(0);
    await expect(authors).toHaveCount(0);
    await refresh.press('Enter');
    await expect(summary).toContainText('0 commits in this period.');
    await expect(summary).toContainText('Lore reported 0 active branches.');
    await expect(page.getByText('No recorded contributions in this period.')).toBeVisible();
    await expect(page.getByText(/Pull request activity is unavailable/)).toBeVisible();
    await exact.press('Enter');
    await expect(table.getByRole('columnheader', { name: 'Pull requests opened' })).toHaveCount(0);
    await expect(dates.first().getByRole('cell')).toHaveText(['0', '0']);

    await refresh.press('Enter');
    await expect(page.getByRole('alert')).toContainText('repository not found');
    await expect(exact).toHaveCount(0);
    await expect(authors).toHaveCount(0);
    await expect(page.getByRole('region', { name: 'Commits trend' })).toHaveCount(0);
    expect(storageRequests).toEqual([]);
    expect(requests).toBe(4);
  });
}

test('production surface: a collecting Activity result stops polling once Lore reports counts', async ({ page }, info) => {
  test.skip(info.project.name !== 'preview', 'Browser fixture test');
  await page.clock.install();
  await stubRepository(page);
  let requests = 0;
  await page.route(`${api}/activity`, (route) =>
    route.fulfill({ json: ++requests === 1 ? activity({ state: 'collecting' }) : activity() }));
  await page.goto(`${root}/activity`);
  await expect(page.getByText(waitingForCollection)).toBeVisible();
  await expect(page.getByRole('region', { name: 'Issues opened trend' })).toBeVisible();
  await expect(page.getByRole('region', { name: 'Commits trend' })).toHaveCount(0);
  await page.getByText('Exact daily counts', { exact: true }).press('Enter');
  await expect(exactCounts(page).getByRole('cell', { name: 'Not available' })).toHaveCount(30);

  await page.clock.runFor(pollInterval);
  await expect(page.getByRole('region', { name: 'Commits trend' })).toContainText('7 today (UTC)');
  await expect(exactCounts(page).getByRole('cell', { name: 'Not available' })).toHaveCount(0);
  await page.clock.runFor(35_000);
  expect(requests).toBe(2);
});

for (const state of ['incomplete', 'unavailable'] as const) {
  test(`production surface: ${state} commit activity is not zero and does not retry automatically`, async ({ page }, info) => {
    test.skip(info.project.name !== 'preview', 'Browser fixture test');
    await page.clock.install();
    await stubRepository(page);
    let requests = 0;
    await page.route(`${api}/activity`, (route) =>
      route.fulfill({ json: ++requests === 1 ? activity({ state: 'collecting' }) : activity({ state }) }));
    await page.goto(`${root}/activity`);
    await expect(page.getByText(waitingForCollection)).toBeVisible();
    await page.clock.runFor(pollInterval);
    await expect(page.getByText(state === 'incomplete'
      ? 'The Lore check was incomplete. Commit totals and contributor counts are not available.'
      : 'Commit activity is unavailable. Use Refresh activity to check again.')).toBeVisible();
    await expect(page.getByRole('region', { name: 'Issues opened trend' })).toBeVisible();
    await expect(page.getByRole('region', { name: 'Commits trend' })).toHaveCount(0);
    await expect(page.getByText('0 commits in this period.')).toHaveCount(0);
    await page.clock.runFor(35_000);
    expect(requests).toBe(2);
  });
}

test('production surface: repository Activity bounds repeated collecting checks', async ({ page }, info) => {
  test.skip(info.project.name !== 'preview', 'Browser fixture test');
  await page.clock.install({ time: observed });
  await page.clock.pauseAt(observed.valueOf() + 3_600_000);
  await stubRepository(page);
  let requests = 0;
  await page.route(`${api}/activity`, (route) => {
    requests++;
    const response = requests === 16 ? activity() : activity({ state: 'collecting' });
    return route.fulfill({ json: { ...response, observed_at: activityCheckStamp(requests) } });
  });
  await page.goto(`${root}/activity`);
  await expect(page.getByText(waitingForCollection)).toBeVisible();
  // Check once after the server's 55-second scan budget, without resetting the 60-second window.
  for (let poll = 1; poll <= 14; poll++) {
    await page.clock.runFor(pollInterval);
    // Wait for Svelte to apply each response before moving the paused clock again.
    await expect(page.locator(`time[datetime="${activityCheckStamp(poll + 1)}"]`)).toBeVisible();
    expect(requests).toBe(poll + 1);
  }
  await expect(page.getByText(collectionNeedsRefresh)).toBeVisible();
  await page.clock.runFor(60_000);
  expect(requests).toBe(15);

  await page.getByRole('button', { name: 'Refresh activity' }).press('Enter');
  await expect(page.getByRole('region', { name: 'Commits trend' })).toContainText('7 today (UTC)');
  expect(requests).toBe(16);
});

test('production surface: a delayed Activity response cannot extend the collection window', async ({ page }, info) => {
  test.skip(info.project.name !== 'preview', 'Browser fixture test');
  await page.clock.install({ time: observed });
  await page.clock.pauseAt(observed.valueOf() + 3_600_000);
  await stubRepository(page);
  const delayedRequest = 14; // The initial request plus the 13th automatic check at 52 seconds.
  let requests = 0;
  const outstanding = Promise.withResolvers<void>();
  await page.route(`${api}/activity`, async (route) => {
    const request = ++requests;
    if (request === delayedRequest) await outstanding.promise;
    await route.fulfill({ json: { ...activity({ state: 'collecting' }), observed_at: activityCheckStamp(request) } });
  });
  try {
    await page.goto(`${root}/activity`);
    await expect(page.getByText(waitingForCollection)).toBeVisible();
    for (let request = 2; request < delayedRequest; request++) {
      await page.clock.runFor(pollInterval);
      await expect(page.locator(`time[datetime="${activityCheckStamp(request)}"]`)).toBeVisible();
    }

    await page.clock.runFor(pollInterval);
    await expect.poll(() => requests).toBe(delayedRequest);
    // Pass the 60-second collection window without exceeding the separate 10-second read timeout.
    await page.clock.runFor(9_000);
    await expect(page.getByText(waitingForCollection)).toBeVisible();
    expect(requests).toBe(delayedRequest);
  } finally {
    outstanding.resolve();
  }

  await expect(page.locator(`time[datetime="${activityCheckStamp(delayedRequest)}"]`)).toBeVisible();
  await expect(page.getByText(collectionNeedsRefresh)).toBeVisible();
  await page.clock.runFor(pollInterval);
  expect(requests).toBe(delayedRequest);
});

test('production surface: a superseded Activity poll cannot restore private results after denial', async ({ page }, info) => {
  test.skip(info.project.name !== 'preview', 'Browser fixture test');
  await page.clock.install();
  await stubRepository(page);
  let requests = 0;
  const outstanding = Promise.withResolvers<void>();
  let finished = false;
  await page.route(`${api}/activity`, async (route) => {
    requests++;
    if (requests === 1) return route.fulfill({ json: activity({ state: 'collecting' }) });
    if (requests === 2) {
      await outstanding.promise;
      try {
        await route.fulfill({ json: activity() });
      } catch {
        // The superseded browser request may already have been cancelled.
      }
      finished = true;
      return;
    }
    return route.fulfill({ status: 403, json: { error: 'Repository administration required.' } });
  });
  try {
    await page.goto(`${root}/activity`);
    await expect(page.getByText(waitingForCollection)).toBeVisible();
    await page.clock.runFor(pollInterval);
    await expect.poll(() => requests).toBe(2);
    await page.getByRole('button', { name: 'Refresh activity' }).press('Enter');
    await expect(page.getByRole('alert')).toContainText('Repository administration required.');
  } finally {
    outstanding.resolve();
  }
  await expect.poll(() => finished).toBe(true);
  await page.clock.runFor(35_000);
  await expect(page.getByRole('alert')).toContainText('Repository administration required.');
  await expect(page.getByRole('table', { name: 'Commit contributors, most commits first' })).toHaveCount(0);
  await expect(exactCounts(page)).toHaveCount(0);
  expect(requests).toBe(3);
});

test('production surface: commit contributors page through ranked rows with the keyboard', async ({ page }, info) => {
  test.skip(info.project.name !== 'preview', 'Browser fixture test');
  await page.setViewportSize({ width: 320, height: 840 });
  await stubRepository(page);
  const people = Array.from({ length: 21 }, (_, i) => ({
    kind: 'recorded', label: `Contributor ${i + 1}`, count: 21 - i,
  }));
  await page.route(`${api}/activity`, (route) => route.fulfill({ json: activity({ people, commits: 231 }) }));
  await page.goto(`${root}/activity`);
  const rows = page.getByRole('table', { name: 'Commit contributors, most commits first' }).locator('tbody tr');
  const pager = page.getByRole('navigation', { name: 'Commit contributor pages' });
  await expect(rows).toHaveCount(20);
  await expect(rows.first()).toContainText('Contributor 1');
  await expect(rows.first().getByRole('cell')).toHaveText('21');
  await pager.getByRole('button', { name: 'Next' }).press('Enter');
  await expect(pager.getByRole('status')).toContainText('Page 2 of 2');
  await expect(rows).toHaveCount(1);
  await expect(rows.first()).toContainText('Contributor 21');
  await expect(rows.first().getByRole('cell')).toHaveText('1');
  await expect(pager.getByRole('button', { name: 'Next' })).toBeFocused();
  await pager.getByRole('button', { name: 'Previous' }).press('Enter');
  await expect(pager.getByRole('status')).toContainText('Page 1 of 2');
  await expect(rows).toHaveCount(20);
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(320);
});

test('production surface: an older Activity response never turns web-only data into Lore commits', async ({ page }, info) => {
  test.skip(info.project.name !== 'preview', 'Browser fixture test');
  await stubRepository(page);
  const legacy = activity();
  await page.route(`${api}/activity`, (route) => route.fulfill({ json: {
    observed_at: legacy.observed_at,
    days: legacy.days.map(({ date, web_commits, issues_opened, pulls_opened }) => ({ date, web_commits, issues_opened, pulls_opened })),
  } }));
  await page.goto(`${root}/activity`);
  await expect(page.getByText('Commit activity is unavailable. Use Refresh activity to check again.')).toBeVisible();
  await expect(page.getByRole('region', { name: 'Issues opened trend' })).toBeVisible();
  await expect(page.getByRole('region', { name: 'Commits trend' })).toHaveCount(0);
  await page.getByText('Exact daily counts', { exact: true }).press('Enter');
  await expect(exactCounts(page).getByRole('cell', { name: 'Not available' })).toHaveCount(30);
});
