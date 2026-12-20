import { type BrowserContext, expect, type Page, test } from './fixture';

const id = '00000000-0000-4000-8000-000000000011';
const issue = '00000000-0000-4000-8000-000000000012';
const other = '00000000-0000-4000-8000-000000000014';
const owner = '00000000-0000-4000-8000-000000000013';
const timestamp = '2026-12-08T10:00:00Z';
const api = `**/api/v1/repos/${id}`;

async function mockBoardShell(page: Page, context: BrowserContext, baseURL: string | undefined) {
  if (!baseURL) throw Error('Missing test route');
  await context.addCookies([{ name: 'sourcelab_csrf', value: 'board-test', url: baseURL }]);
  await page.route('**/api/v1/auth/me', (route) => route.fulfill({ json: {
    user: { id: owner, username: 'river', email: 'river@example.test' },
  } }));
  await page.route('**/api/v1/instance', (route) => route.fulfill({ json: {
    name: 'SourceLab', allow_public_registration: true, default_repository_visibility: 'private',
  } }));
  await page.route('**/api/v1/repos/by-path/river/board', (route) => route.fulfill({ json: {
    id, project_id: '00000000-0000-4000-8000-000000000017', owner: 'river', slug: 'board', description: '',
    visibility: 'private', provisioning_state: 'active', archived: false, issues_enabled: true, pulls_enabled: true,
    lore_remote_name: 'river/board', lore_remote_url: null, created_at: timestamp,
  } }));
  await page.route(`${api}/open-counts`, (route) => route.fulfill({ json: { open_issues: 1, open_pull_requests: 0 } }));
  await page.route(`${api}/permissions`, (route) => route.fulfill({ json: {
    can_view: true, can_write: true, can_admin: false, can_create_issue: true,
    archived: false, issues_enabled: true, pulls_enabled: true,
  } }));
  await page.route('**/api/v1/user/work/recent', (route) => route.fulfill({ status: 204 }));
  await page.route(`${api}/issues?*`, (route) => route.fulfill({ json: {
    items: [[issue, 'Inspect ordering'], [other, 'Review notes']].map(([issueId, title]) => ({
      id: issueId, repository_id: id, title, body: '', author_id: owner,
      state: 'open', created_at: timestamp, updated_at: timestamp,
    })),
    total: 2, page: 1, per_page: 30, total_pages: 1,
  } }));
}

test('production surface moves actual issue links on a mobile board and recovers stale focus and draft', async ({ page, context, baseURL }) => {
  await page.setViewportSize({ width: 390, height: 850 });
  await page.emulateMedia({ colorScheme: 'dark' });
  await mockBoardShell(page, context, baseURL);
  let revision = 0;
  let lane = '';
  let writable = true;
  let stale = true;
  await page.route(`${api}/issue-board`, (route) => {
    const req = route.request();
    if (req.method() === 'PATCH') {
      expect(req.headers()['x-csrf-token']).toBe('board-test');
      expect(req.postDataJSON()).toEqual({ revision, operation: revision ? 'move' : 'add', issue_id: issue, lane: revision ? 'done' : 'todo' });
      if (revision && stale) {
        stale = false;
        return route.fulfill({ status: 409, json: { error: 'The board or issue changed. Reload the board and try again.' } });
      }
      revision++;
      lane = req.postDataJSON().lane;
    }
    return route.fulfill({ json: {
      revision, enabled: true, archived: false, can_edit: writable, limit: 100,
      cards: lane ? [{ issue_id: issue, title: 'Inspect ordering', state: 'open', lane, position: 1 }] : [],
    } });
  });

  await page.goto('/river/board/issues/board');
  await page.getByRole('searchbox', { name: 'Find an issue' }).fill('ordering');
  await page.getByRole('button', { name: 'Search issues', exact: true }).press('Enter');
  await page.getByLabel('Issue to add').selectOption(issue);
  await page.getByRole('button', { name: 'Add card', exact: true }).press('Enter');
  const source = page.getByRole('region', { name: /^To do/ });
  const done = page.getByRole('region', { name: /^Done/ });
  await expect(source.getByRole('link', { name: 'Inspect ordering' })).toBeFocused();
  const pending = page.getByLabel('Issue to add');
  await pending.selectOption(other);
  await page.getByLabel('Add to').selectOption('in_progress');
  await source.getByLabel('Move Inspect ordering to column').press('End');
  await expect(page.getByRole('alert')).toContainText('Reload the board');
  const reload = page.getByRole('button', { name: 'Reload board' });
  await expect(reload).toBeFocused();
  await expect(reload).toBeInViewport();
  await expect(source.getByLabel('Move Inspect ordering to column')).toHaveValue('todo');
  await expect(pending).toHaveValue(other);
  expect(revision).toBe(1);

  await page.keyboard.press('Enter');
  await expect(page.getByRole('heading', { name: 'Issue board', exact: true })).toBeFocused();
  await expect(pending).toHaveValue(other);
  await expect(page.getByLabel('Add to')).toHaveValue('in_progress');
  await expect(page.getByRole('searchbox', { name: 'Find an issue' })).toHaveValue('ordering');
  expect(revision).toBe(1);

  await source.getByLabel('Move Inspect ordering to column').press('End');
  await expect(done.getByRole('link', { name: 'Inspect ordering' })).toHaveAttribute('href', `/river/board/issues/${issue}`);
  await expect(done.getByText('Open issue')).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(390);
  writable = false;
  await page.reload();
  await expect(done.getByRole('link', { name: 'Inspect ordering' })).toBeVisible();
  await expect(page.getByRole('searchbox', { name: 'Find an issue' })).toHaveCount(0);
});

for (const width of [320, 1440]) {
  test(`action denial rechecks the board capability without retrying the write at ${width}px`, async ({ page, context, baseURL }) => {
    await page.setViewportSize({ width, height: 850 });
    await mockBoardShell(page, context, baseURL);
    let recoveryReads = 0;
    let writes = 0;
    await page.route(`${api}/issue-board`, (route) => {
      if (route.request().method() === 'PATCH') {
        writes++;
        expect(route.request().postDataJSON()).toEqual({ revision: 1, operation: 'move', issue_id: issue, lane: 'todo' });
        return route.fulfill({ status: 403, json: { error: 'Repository write access is required to edit this board.' } });
      }
      if (writes) recoveryReads++;
      return route.fulfill({ json: {
        revision: writes ? 2 : 1, enabled: true, archived: false, can_edit: !writes, limit: 100,
        cards: [{ issue_id: issue, title: 'Inspect ordering', state: 'open', lane: writes ? 'in_progress' : 'done', position: 1 }],
      } });
    });
    await page.goto('/river/board/issues/board');
    const move = page.getByLabel('Move Inspect ordering to column');
    await move.press('Home');
    const notice = page.getByRole('alert');
    await expect(notice).toContainText('Repository write access is required');
    await expect(notice).toBeFocused();
    await expect(notice).toBeInViewport();
    await expect(move).toHaveCount(0);
    await expect(page.getByText('Repository writers can add and move cards. You have read-only access.')).toBeVisible();
    // Permission reconciliation cannot replace the visible cards/revision;
    // the user decides whether to load a newer snapshot.
    await expect(page.getByRole('region', { name: /^Done/ }).getByRole('link', { name: 'Inspect ordering' })).toBeVisible();
    expect(recoveryReads).toBe(1);
    expect(writes).toBe(1);

    await page.getByRole('button', { name: 'Reload board' }).press('Enter');
    await expect(page.getByRole('region', { name: /^In progress/ }).getByRole('link', { name: 'Inspect ordering' })).toBeVisible();
    await expect(page.getByRole('heading', { name: 'Issue board', exact: true })).toBeFocused();
    expect(writes).toBe(1);
  });
}

test('unrelated transport errors preserve board controls and can recover without a write retry', async ({ page, context, baseURL }) => {
  await mockBoardShell(page, context, baseURL);
  let recoveryReads = 0;
  let writes = 0;
  await page.route(`${api}/issue-board`, (route) => {
    if (route.request().method() === 'PATCH') {
      writes++;
      return route.fulfill({ status: 503, json: { error: 'Try again shortly.' } });
    }
    if (writes && ++recoveryReads === 1) return route.fulfill({ status: 503, json: { error: 'Board could not be reloaded.' } });
    return route.fulfill({ json: {
      revision: 4, enabled: true, archived: false, can_edit: true, limit: 100,
      cards: [{ issue_id: issue, title: 'Inspect ordering', state: 'open', lane: 'done', position: 1 }],
    } });
  });
  await page.goto('/river/board/issues/board');
  const move = page.getByLabel('Move Inspect ordering to column');
  await move.press('Home');
  const notice = page.getByRole('alert');
  await expect(notice).toHaveText('Try again shortly.');
  await expect(notice).toBeFocused();
  await expect(move).toBeEnabled();
  await expect(move).toHaveValue('done');
  expect(recoveryReads).toBe(0);

  const reload = page.getByRole('button', { name: 'Reload board' });
  await reload.press('Enter');
  await expect(notice).toHaveText('Board could not be reloaded.');
  await expect(reload).toBeFocused();
  await expect(page.getByRole('link', { name: 'Inspect ordering' })).toBeVisible();
  await expect(move).toBeEnabled();
  expect(recoveryReads).toBe(1);
  expect(writes).toBe(1);
});

test('verified loss of private board read access removes stale card data', async ({ page, context, baseURL }) => {
  await mockBoardShell(page, context, baseURL);
  let rejected = false;
  await page.route(`${api}/issue-board`, (route) => {
    if (route.request().method() === 'PATCH') rejected = true;
    if (rejected) return route.fulfill({ status: 404, json: { error: 'not found' } });
    return route.fulfill({ json: {
      revision: 1, enabled: true, archived: false, can_edit: true, limit: 100,
      cards: [{ issue_id: issue, title: 'Private board issue', state: 'open', lane: 'done', position: 1 }],
    } });
  });
  await page.goto('/river/board/issues/board');
  await page.getByLabel('Move Private board issue to column').press('Home');
  const notice = page.getByRole('alert');
  await expect(notice).toHaveText('This issue board is no longer available to you.');
  await expect(notice).toBeFocused();
  await expect(page.getByRole('link', { name: 'Private board issue' })).toHaveCount(0);
  await expect(page.getByRole('button', { name: 'Retry' })).toBeVisible();
});
