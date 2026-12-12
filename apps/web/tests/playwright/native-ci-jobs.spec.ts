import { expect, test } from '@playwright/test';

const repo = {
  id: '10000000-0000-4000-8000-000000000051', project_id: '10000000-0000-4000-8000-000000000050',
  owner: 'river', slug: 'renderer', description: '', visibility: 'private', archived: false,
  issues_enabled: true, pulls_enabled: true, provisioning_state: 'active',
  lore_remote_name: 'river/renderer', lore_remote_url: 'lores://forge.example.test/renderer',
  created_at: '2026-12-01T00:00:00Z',
};
const user = { id: '10000000-0000-4000-8000-000000000053', username: 'river', email: 'river@example.test' };
const runnerId = '10000000-0000-4000-8000-000000000054';
const id = '10000000-0000-4000-8000-000000000055';
const nextId = '10000000-0000-4000-8000-000000000056';
const branch = 'a'.repeat(32);
const revision = 'b'.repeat(64);
const now = 1770000000;

for (const { width, theme } of [{ width: 390, theme: 'dark' }, { width: 1440, theme: 'light' }] as const) {
  test(`native runner settings manage protected job outputs and retries at ${width}px (${theme})`, async ({ page, context, baseURL }) => {
    if (!baseURL) throw Error('Preview URL is required');
    await page.setViewportSize({ width, height: 850 });
    await page.emulateMedia({ colorScheme: theme });
    await context.addCookies([{ name: 'versionlab_csrf', value: 'runner-controls', url: baseURL }]);
    await page.route('**/api/v1/auth/me', (route) => route.fulfill({ json: { user } }));
    await page.route('**/api/v1/instance', (route) => route.fulfill({ json: { name: 'VersionLab', allow_public_registration: true, default_repository_visibility: 'private' } }));
    await page.route('**/api/v1/repos/by-path/river/renderer', (route) => route.fulfill({ json: repo }));
    const path = `**/api/v1/repos/${repo.id}`;
    await page.route(`${path}/permissions`, (route) => route.fulfill({ json: {
      can_view: true, can_write: true, can_admin: true, can_create_issue: true,
      archived: false, issues_enabled: true, pulls_enabled: true,
    } }));
    await page.route(`${path}/settings?*`, (route) => route.fulfill({ json: {
      repository: repo, owner: user, collaborators: [], default_branch_supported: true,
      storage: { storage_bytes: 0, revision_count: 0, latest_revision: '', stats_available: false },
    } }));
    await page.route(`${path}/open-counts`, (route) => route.fulfill({ json: { open_issues: 0, open_pull_requests: 0 } }));
    await page.route('**/api/v1/user/work/recent', (route) => route.fulfill({ status: 204 }));
    await page.route(`${path}/branch-catalog`, (route) => route.fulfill({ json: {
      branches: [{id: branch, name: 'main', category: 'default', revision, current: true}], default_id: branch, can_publish: true,
    } }));
    await page.route(`${path}/revision-status-credentials`, (route) => route.fulfill({ json: [] }));
    await page.route(`${path}/revision-status-identities`, (route) => route.fulfill({ json: [] }));

    let registered = false;
    const row = { id: runnerId, repository_id: repo.id, native_repository_id: 'c'.repeat(32),
      branch_id: branch, context: 'ci/game', expires_at: now+86400, pull_requests: true };
    await page.route(`${path}/ci-runners`, (route) => {
      if (route.request().method() === 'POST') {
        expect(route.request().headers()['x-csrf-token']).toBe('runner-controls');
        expect(route.request().postDataJSON()).toEqual({ branch_id: branch, context: 'ci/game', expires_in_days: 90, pull_requests: true });
        registered = true;
        return route.fulfill({ status: 201, json: { ...row, token: 'sl_runner_disposable-fixture' } });
      }
      return route.fulfill({ json: registered ? [row] : [] });
    });
    let state = 'success';
    let jobId = id;
    const jobsUrl = `${path}/ci-runners/${runnerId}/jobs`;
    await page.route(jobsUrl, (route) => route.fulfill({ json: [{
      id: jobId, branch_id: branch, revision, state, attempts: 1, created_at: now,
      finished_at: state === 'queued' ? 0 : now+10, log_available: state === 'success', artifact_available: state === 'success',
    }] }));
    await page.route(`${jobsUrl}/*/retry`, (route) => {
      expect(route.request().method()).toBe('POST');
      expect(route.request().headers()['x-csrf-token']).toBe('runner-controls');
      state = 'queued';
      jobId = nextId;
      return route.fulfill({ status: 204 });
    });
    await page.route(`${jobsUrl}/*/cancel`, (route) => {
      expect(route.request().url()).toContain(nextId);
      expect(route.request().method()).toBe('POST');
      state = 'cancelled';
      return route.fulfill({ status: 204 });
    });
    await page.goto('/river/renderer/settings/revision-status');
    const panel = page.getByRole('region', { name: 'VersionLab runners' });
    await panel.getByLabel('Runner check context').fill(row.context);
    await panel.getByLabel('Include pull requests targeting this branch').check();
    await panel.getByRole('button', { name: 'Register runner' }).click();
    await expect(panel.getByText('Includes pull requests', { exact: false })).toBeVisible();
    await panel.getByRole('button', { name: 'Hide runner token' }).click();
    await panel.getByRole('button', { name: 'View jobs' }).click();
    const jobs = panel.getByRole('list', { name: 'Recent runner jobs' });
    await expect(jobs.getByRole('link', { name: 'View build log' })).toHaveAttribute('href', `/api/v1/repos/${repo.id}/ci-runners/${runnerId}/jobs/${id}/output/log`);
    await expect(jobs.getByRole('link', { name: 'Download artifacts' })).toHaveAttribute('download', '');
    await jobs.getByRole('button', {name:'Retry job'}).click();
    await jobs.getByRole('button', {name:'Confirm retry'}).click();
    await expect(jobs.getByText('queued', { exact: false })).toBeVisible();
    await expect(jobs.getByRole('link', { name: 'View build log' })).toHaveCount(0);
    await jobs.getByRole('button', {name:'Cancel job'}).click();
    await jobs.getByRole('button', {name:'Confirm cancel'}).click();
    await expect(jobs.getByText('cancelled', { exact: false })).toBeVisible();
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
  });
}
