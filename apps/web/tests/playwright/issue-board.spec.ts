import { expect, test } from '@playwright/test';

const id = '00000000-0000-4000-8000-000000000011';
const issue = '00000000-0000-4000-8000-000000000012';
const owner = '00000000-0000-4000-8000-000000000013';
const timestamp = '2026-12-08T10:00:00Z';

test('production surface moves actual issue links on a mobile board', async ({ page, context, baseURL }) => {
  if (!baseURL) throw Error('Missing test route');
  await page.setViewportSize({ width: 390, height: 850 });
  await page.emulateMedia({ colorScheme: 'dark' });
  await context.addCookies([{ name: 'versionlab_csrf', value: 'board-test', url: baseURL }]);
  await page.route('**/api/v1/auth/me', (route) => route.fulfill({ json: {
    user: { id: owner, username: 'river', email: 'river@example.test' },
  } }));
  await page.route('**/api/v1/instance', (route) => route.fulfill({ json: {
    name: 'VersionLab', allow_public_registration: true, default_repository_visibility: 'private',
  } }));
  await page.route('**/api/v1/repos/by-path/river/board', (route) => route.fulfill({ json: {
    id, project_id: '00000000-0000-4000-8000-000000000017', owner: 'river', slug: 'board', description: '',
    visibility: 'private', provisioning_state: 'active', archived: false, issues_enabled: true, pulls_enabled: true,
    lore_remote_name: 'river/board', lore_remote_url: null, created_at: timestamp,
  } }));
  const api = `**/api/v1/repos/${id}`;
  await page.route(`${api}/open-counts`, (route) => route.fulfill({ json: { open_issues: 1, open_pull_requests: 0 } }));
  await page.route(`${api}/permissions`, (route) => route.fulfill({ json: {
    can_view: true, can_write: true, can_admin: false, can_create_issue: true,
    archived: false, issues_enabled: true, pulls_enabled: true,
  } }));
  await page.route('**/api/v1/user/work/recent', (route) => route.fulfill({ status: 204 }));
  await page.route(`${api}/issues?*`, (route) => route.fulfill({ json: {
    items: [{ id: issue, repository_id: id, title: 'Inspect ordering', body: '', author_id: owner,
      state: 'open', created_at: timestamp, updated_at: timestamp }],
    total: 1, page: 1, per_page: 30, total_pages: 1,
  } }));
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
  await source.getByLabel('Move Inspect ordering to column').selectOption('done');
  await expect(page.getByRole('alert')).toContainText('Reload the board');
  await page.getByRole('button', { name: 'Reload board' }).click();
  await source.getByLabel('Move Inspect ordering to column').selectOption('done');
  await expect(done.getByRole('link', { name: 'Inspect ordering' })).toHaveAttribute('href', `/river/board/issues/${issue}`);
  await expect(done.getByText('Open issue')).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(390);
  writable = false;
  await page.reload();
  await expect(done.getByRole('link', { name: 'Inspect ordering' })).toBeVisible();
  await expect(page.getByRole('searchbox', { name: 'Find an issue' })).toHaveCount(0);
});
