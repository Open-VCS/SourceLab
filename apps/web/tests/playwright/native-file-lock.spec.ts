import { expect, test } from './fixture';

const repo = '00000000-0000-4000-8000-000000000041';
const branch = 'a'.repeat(32);
const revision = 'b'.repeat(64);
const file = 'Content/Prop.uasset';
const api = `**/api/v1/repos/${repo}`;
const branchInfo = { id: branch, name: 'main', category: '', revision, current: true };

for (const [width, scheme] of [[390, 'dark'], [1440, 'light']] as const) {
  test(`production surface manages advisory native file locks at ${width}px`, async ({ page, context, baseURL }) => {
    if (!baseURL) throw Error('Preview URL is required');
    await page.setViewportSize({ width, height: 880 });
    await page.emulateMedia({ colorScheme: scheme });
    await context.addCookies([{ name: 'sourcelab_csrf', value: 'fixture-lock-csrf', url: baseURL }]);
    await page.route('**/api/v1/auth/me', (req) => req.fulfill({ json: {
      user: { id: '00000000-0000-4000-8000-000000000042', username: 'river', email: 'river@example.test' },
    } }));
    await page.route('**/api/v1/instance', (req) => req.fulfill({ json: { name: 'SourceLab', default_repository_visibility: 'private', allow_public_registration: true } }));
    await page.route('**/api/v1/repos/by-path/river/renderer', (req) => req.fulfill({ json: {
      id: repo, project_id: '00000000-0000-4000-8000-000000000043', owner: 'river', slug: 'renderer',
      description: '', visibility: 'private', archived: false, issues_enabled: true, pulls_enabled: true,
      provisioning_state: 'active', lore_remote_name: 'river/renderer', lore_remote_url: null, created_at: '2026-12-01T00:00:00Z',
    } }));
    await page.route(`${api}/permissions`, (req) => req.fulfill({ json: {
      can_view: true, can_write: true, can_admin: true, can_create_issue: true, archived: false, issues_enabled: true, pulls_enabled: true,
    } }));
    await page.route(`${api}/open-counts`, (req) => req.fulfill({ json: { open_issues: 0, open_pull_requests: 0 } }));
    await page.route(`${api}/branch-catalog`, (req) => req.fulfill({ json: { branches: [branchInfo], default_id: branch, can_publish: true } }));
    await page.route(`${api}/tree**`, (req) => req.fulfill({ json: { entries: [{ path: file, kind: 'file' }], revision, verified_revision: revision } }));
    await page.route(`${api}/history?*`, (req) => req.fulfill({ json: { entries: [{ revision, summary: 'Import PROP' }], has_more: false, total: 1 } }));
    await page.route(`${api}/readme?*`, (req) => req.fulfill({ status: 404, json: { error: 'No README' } }));
    await page.route(`${api}/file?*`, (req) => req.fulfill({ json: { path: file, revision, content: '[binary file]', is_binary: true } }));
    await page.route('**/api/v1/user/work/recent', (req) => req.fulfill({ status: 204 }));
    let state: 'unlocked' | 'mine' | 'theirs' | 'stale' = 'unlocked';
    const actions: string[] = [];
    await page.route(`${api}/file-lock**`, (req) => {
      const request = req.request();
      if (request.method() === 'POST') {
        expect(request.headers()['x-csrf-token']).toBe('fixture-lock-csrf');
        const input = request.postDataJSON();
        expect(input).toMatchObject({ path: file, branch, revision });
        actions.push(input.action);
        state = input.action === 'acquire' ? 'mine' : 'unlocked';
      } else {
        const query = new URL(request.url()).searchParams;
        expect(query.get('path')).toBe(file);
        expect(query.get('revision')).toBe(revision);
      }
      if (state === 'stale') return req.fulfill({ status: 409, json: { error: 'Open the current branch tip to use its file lock' } });
      return req.fulfill({ json: {
        branch, revision, locked: state !== 'unlocked', owner: state === 'mine' ? 'river' : state === 'theirs' ? 'fern' : '',
        locked_at: state === 'unlocked' ? undefined : 1796744969148, held_by_you: state === 'mine',
        can_release: state === 'mine', can_acquire: state === 'unlocked',
      } });
    });

    await page.goto(`/river/renderer?${new URLSearchParams({ branch, revision, file })}`);
    const control = page.getByRole('region', { name: 'Native file lock' });
    await control.getByRole('button', { name: 'File lock', exact: true }).click();
    await expect(control.getByText('Advisory lock:', { exact: false })).toBeVisible();
    await expect(control.getByText('Unlocked', { exact: true })).toBeVisible();
    await control.getByRole('button', { name: 'Acquire lock' }).click();
    await expect(control.getByText('Locked by you')).toBeVisible();
    await control.getByRole('button', { name: 'Release my lock' }).click();
    await expect(control.getByText('Unlocked', { exact: true })).toBeVisible();
    expect(actions).toEqual(['acquire', 'release']);
    state = 'theirs';
    await control.getByRole('button', { name: 'Refresh lock status' }).click();
    await expect(control.getByText('Locked by fern')).toBeVisible();
    await expect(control.getByRole('button', { name: 'Release my lock' })).toHaveCount(0);
    state = 'stale';
    await control.getByRole('button', { name: 'Refresh lock status' }).click();
    await expect(control.getByRole('alert')).toContainText('Open the current branch tip');
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
  });
}
