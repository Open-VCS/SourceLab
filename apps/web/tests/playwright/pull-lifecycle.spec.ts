import { expect, type Page, test } from './fixture';

const pullID = '00000000-0000-4000-8000-000000000064';
const repoID = '00000000-0000-4000-8000-000000000060';
const repositoryPath = '/river/renderer';
const location = repositoryPath + '/pulls/' + pullID;
const endpoint = '**/api/v1/user/work/pulls/' + pullID;
const timestamp = '2026-12-16T13:00:00Z';
const details = {
  id: pullID, kind: 'pull', title: 'Improve renderer tests', state: 'merged',
  description: 'Already merged', repository: 'river/renderer', repository_id: repoID,
  repository_href: repositoryPath, href: location, occurred_at: timestamp,
  source_branch: 'feature', target_branch: 'main',
  can_manage_people: false, can_change_state: false, can_merge: false,
  assignees: [], reviewers: [],
};

async function prepare(page: Page, { readOnly = false } = {}) {
  await page.route('**/api/v1/auth/me', route => route.fulfill({ json: {
    user: { id: '00000000-0000-4000-8000-000000000062', username: 'river', email: 'river@example.test' },
  } }));
  await page.route('**/api/v1/instance', route => route.fulfill({ json: {
    name: 'SourceLab', default_repository_visibility: 'private', allow_public_registration: true,
    read_only: readOnly,
  } }));
  await page.route('**/api/v1/repos/by-path' + repositoryPath, route => route.fulfill({ json: {
    id: repoID, project_id: '00000000-0000-4000-8000-000000000041',
    owner: 'river', slug: 'renderer', description: '', visibility: 'public', archived: false, issues_enabled: true,
    pulls_enabled: true, provisioning_state: 'active', lore_remote_name: 'river/renderer', lore_remote_url: null,
    created_at: timestamp,
  } }));
  const repo = '**/api/v1/repos/' + repoID;
  await page.route(repo + '/permissions', route => route.fulfill({ json: {
    can_view: true, can_write: false, can_admin: false, can_create_issue: false,
    archived: false, issues_enabled: true, pulls_enabled: true,
  } }));
  await page.route(repo + '/pulls?*', route => route.fulfill({ json: { items: [], total: 0, page: 1, per_page: 20, total_pages: 0 } }));
  await page.route(repo + '/pulls/' + pullID + '/merge', route => route.fulfill({ json: { state: 'merged' } }));
  await page.route(repo + '/pulls/' + pullID + '/merge-job', route => route.fulfill({ json: { enabled: false, job: null } }));
  await page.route(endpoint + '/discussion?*', route => route.fulfill({ json: {
    items: [], next_offset: null, can_comment: false, can_review: false, summary: { approved: 0, changes_requested: 0 },
  } }));
}

for (const width of [1440, 390]) {
  test('delete request confirms, preserves focus and retries without changing branches at ' + width + 'px', async ({ page, context, baseURL }) => {
    if (!baseURL) throw Error('Preview URL required');
    await page.setViewportSize({ width, height: 850 });
    await page.emulateMedia({ colorScheme: width === 390 ? 'dark' : 'light' });
    await context.addCookies([{ name: 'sourcelab_csrf', value: 'delete-csrf', url: baseURL }]);
    await prepare(page);
    let writes = 0;
    let release = () => {};
    const reject = new Promise<void>((resolve) => { release = resolve; });
    await page.route(endpoint, async route => {
      if (route.request().method() === 'GET') {
        return route.fulfill({ json: { ...details, can_delete: true } });
      }
      expect(route.request().method()).toBe('DELETE');
      expect(route.request().headers()['x-csrf-token']).toBe('delete-csrf');
      expect(route.request().postData()).toBeNull();
      if (++writes === 1) {
        await reject;
        return route.fulfill({ status: 409, json: { error: 'A merge has not settled yet.' } });
      }
      return route.fulfill({ status: 204 });
    });
    await page.goto(location);
    const trigger = page.getByRole('button', { name: 'Delete pull request', exact: true });
    const dialog = page.getByRole('dialog', { name: 'Delete pull request?' });
    const cancel = dialog.getByRole('button', { name: 'Cancel' });
    await trigger.focus();
    await trigger.press('Enter');
    await expect(cancel).toBeFocused();
    await expect(dialog).toContainText("won't change branches or undo a merge");
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
    await page.keyboard.press('Escape');
    await expect(dialog).toBeHidden();
    await expect(trigger).toBeFocused();
    await trigger.press('Enter');
    await page.mouse.click(8, 8);
    await expect(dialog).toBeHidden();
    await expect(trigger).toBeFocused();
    expect(writes).toBe(0);

    await trigger.press('Enter');
    await page.keyboard.press('Tab');
    await expect(dialog.getByRole('button', { name: 'Confirm deletion' })).toBeFocused();
    await page.keyboard.press('Enter');
    await expect.poll(() => writes).toBe(1);
    await expect(dialog.getByRole('button', { name: 'Deleting…' })).toBeDisabled();
    await page.keyboard.press('Escape');
    await page.mouse.click(8, 8);
    await expect(dialog).toBeVisible();
    release();
    await expect(dialog.getByRole('alert')).toContainText('A merge has not settled yet.');
    await expect(cancel).toBeFocused();
    expect(writes).toBe(1);
    await dialog.getByRole('button', { name: 'Confirm deletion' }).click();
    await expect(page).toHaveURL(repositoryPath + '?view=pulls');
    await expect(page.getByRole('navigation', { name: 'Pull request status' })).toBeVisible();
    await expect(page.getByRole('link', { name: details.title })).toHaveCount(0);
    expect(writes).toBe(2);
  });
}

test('deletion action stays hidden for denied, blocked and read-only pull requests', async ({ page }) => {
  for (const state of ['denied', 'blocked', 'readonly']) {
    await prepare(page, { readOnly: state === 'readonly' });
    await page.route(endpoint, route => {
      expect(route.request().method()).toBe('GET');
      return route.fulfill({ json: {
        ...details, can_delete: state === 'readonly',
        ...(state === 'blocked' ? { delete_blocked_reason: 'This review is retained for mirror synchronization.' } : {}),
      } });
    });
    await page.goto(location);
    await expect(page.getByRole('heading', { name: details.title })).toBeVisible();
    if (state === 'blocked') await expect(page.getByText('This review is retained for mirror synchronization.')).toBeVisible();
    await expect(page.getByRole('button', { name: 'Delete pull request', exact: true })).toHaveCount(0);
  }
});
