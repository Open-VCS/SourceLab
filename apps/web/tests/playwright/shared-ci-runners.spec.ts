import { expect, type Page, test } from './fixture';

const uuid = (suffix: string) => `00000000-0000-4000-8000-0000000000${suffix}`;
const org = { id: uuid('91'), slug: 'studio', name: 'Studio', created_at: '2026-12-01T00:00:00Z' };
const user = { id: uuid('92'), username: 'river', email: 'river@example.test', is_admin: true };
const repo = {
  id: uuid('93'), project_id: uuid('94'), owner: 'river', slug: 'renderer',
  description: '', visibility: 'private', archived: false, issues_enabled: true, pulls_enabled: true,
  provisioning_state: 'active', lore_remote_name: 'river/renderer',
  lore_remote_url: 'lores://example.test/river/renderer', created_at: org.created_at,
};
const team = { id: uuid('95'), name: 'Build engineers', revision: uuid('96'), membership_ids: [], repository_ids: [repo.id] };
const api = `**/api/v1/repos/${repo.id}`;
const teamAPI = `**/api/v1/teams/${org.id}`;
const origin = '/river/renderer';
const csrf = 'shared-runner-browser-fixture';
const token = 'sl_shared_runner_browser-fixture';
const branch = { id: 'a'.repeat(32), name: 'main', category: '', revision: 'c'.repeat(64), current: true };

async function routeCommon(page: Page, admin = true) {

  await page.route('**/api/v1/auth/me', (route) => route.fulfill({ json: { user: { ...user, is_admin: admin } } }));
  await page.route('**/api/v1/instance', (route) => route.fulfill({ json: { name: 'SourceLab', allow_public_registration: true } }));
  await page.route('**/api/v1/user/work/directory?*', (route) => route.fulfill({ json: { items: [], next_offset: null } }));
  await page.route('**/api/v1/user/work/recent', (route) => route.fulfill({ status: 204 }));
  await page.route('**/api/v1/repos/by-path/river/renderer', (route) => route.fulfill({ json: repo }));
  await page.route(`${api}/settings*`, (route) => admin ? route.fulfill({ json: {
    repository: repo, owner: user, collaborators: [], default_branch_supported: true,
    storage: { storage_bytes: 0, revision_count: 0, latest_revision: '', stats_available: false },
  } }) : route.fulfill({ status: 403, json: { error: 'Repository administrator required' } }));
  await page.route(`${api}/permissions`, (route) => route.fulfill({ json: {
    can_view: true, can_write: true, can_admin: admin, can_create_issue: true,
    archived: false, issues_enabled: true, pulls_enabled: true,
  } }));
  await page.route(`${api}/open-counts`, (route) => route.fulfill({ json: { open_issues: 0, open_pull_requests: 0 } }));
  await page.route(`${api}/ci-pool-runners`, (route) => route.fulfill({ json: [] }));
  await page.route(teamAPI, (route) => route.fulfill({ json: org }));
  await page.route(`${teamAPI}/members`, (route) => route.fulfill({ json: [{
    id: uuid('97'), team_id: org.id, user_id: user.id, role: admin ? 'owner' : 'guest', created_at: org.created_at,
  }] }));
  await page.route(`${teamAPI}/access-groups`, (route) => route.fulfill({ json: { access_groups: [team], repositories: [] } }));
}

const scopes = [
  { scope: 'instance', scopeId: '', path: '**/api/v1/admin/ci-shared-runners', url: '/admin/runners' },
  { scope: 'access_group', scopeId: team.id, path: `${teamAPI}/access-groups/${team.id}/ci-shared-runners`, url: `/dashboard/directory?view=team&id=${org.id}` },
  { scope: 'repository', scopeId: repo.id, path: `${api}/ci-shared-runners`, url: `${origin}/settings/runners` },
] as const;

for (const [width, theme, executor] of [[1280, 'light', 'docker'], [390, 'dark', 'kubernetes']] as const) {
  test(`register and revoke ${executor} workers in all three registry scopes at ${width}px`, async ({ page, context, baseURL }, info) => {
    test.skip(info.project.name !== 'preview', 'Uses intercepted API contracts against the SourceLab frontend.');
    if (!baseURL) throw new Error('Preview URL is required');
    await page.setViewportSize({ width, height: 850 });
    await page.emulateMedia({ colorScheme: theme });
    await context.addCookies([{ name: 'sourcelab_csrf', value: csrf, url: baseURL }]);
    await routeCommon(page);
    await page.route(`${api}/ci-shared-runner-grants`, (route) => route.fulfill({ json: { grants: [], available_access_groups: [] } }));

    for (const { scope, scopeId, path, url } of scopes) {
      const runner = {
        id: uuid('98'), scope, scope_id: scopeId, name: 'Build host', expires_at: 1800000000,
        executor, os: 'linux', arch: executor === 'docker' ? 'arm64' : 'amd64', tags: ['Build-GPU', 'ue.5'], run_untagged: false,
      };
      let active = false;
      let blocked = false;
      await page.route(`${path}**`, (route) => {
        const request = route.request();
        if (request.method() === 'GET') return route.fulfill({ json: active ? [{ ...runner, registration_blocked: blocked }] : [] });
        expect(request.headers()['x-csrf-token']).toBe(csrf);
        if (request.method() === 'DELETE') {
          expect(request.url()).toContain(`/${runner.id}`);
          active = false;
          return route.fulfill({ status: 204 });
        }
        expect(request.postDataJSON()).toEqual({
          name: runner.name, expires_in_days: 90, executor, os: 'linux',
          arch: runner.arch, tags: runner.tags, run_untagged: false,
        });
        active = true;
        return route.fulfill({ status: 201, json: { ...runner, token } });
      });
      await page.goto(url);
      if (scope === 'access_group') {
        await page.getByRole('button', { name: 'Access groups', exact: true }).click();
        await page.getByRole('button', { name: `Runners for ${team.name}` }).click();
      }
      const panel = scope === 'repository' ? page.getByRole('region', { name: 'Repository runners' }) : page;
      await expect(panel.getByText('No active runner registrations.')).toBeVisible();
      const runnerName = panel.getByLabel('Runner name', { exact: true });
      const executorControl = panel.getByRole('combobox', { name: 'Executor', exact: true });
      const registerButton = panel.getByRole('button', { name: 'Register shared runner' });
      const refreshButton = panel.getByRole('button', { name: 'Refresh runners' });
      const height = width === 390 ? '44px' : '40px';
      for (const control of [runnerName, executorControl, registerButton, refreshButton]) {
        await expect(control).toHaveCSS('height', height);
      }
      await expect(registerButton).toBeDisabled();
      const quietColor = await refreshButton.evaluate((button) => getComputedStyle(button).backgroundColor);
      await refreshButton.hover();
      await expect(refreshButton).not.toHaveCSS('background-color', quietColor);
      await page.keyboard.press('Tab');
      await refreshButton.focus();
      await expect(refreshButton).toHaveCSS('outline-style', 'solid');
      await expect(refreshButton).toHaveCSS('outline-width', '2px');
      await runnerName.fill(runner.name);
      await expect(registerButton).not.toHaveCSS('background-color', quietColor);
      await panel.getByRole('combobox', { name: 'Executor', exact: true }).selectOption(executor);
      if (executor === 'docker') await panel.getByLabel('Architecture').selectOption('arm64');
      else await expect(panel.getByLabel('Architecture')).toHaveCount(0);
      await panel.getByLabel('Run untagged jobs').uncheck();
      await panel.getByLabel('Runner tags').fill('Build-GPU, Build-GPU');
      await panel.getByRole('button', { name: 'Register shared runner' }).click();
      await expect(panel.getByRole('alert')).toContainText('unique, comma-separated tags');
      await panel.getByLabel('Runner tags').fill('Build-GPU, ue.5');
      await panel.getByRole('button', { name: 'Register shared runner' }).click();
      await expect(panel.getByLabel('Runner token')).toHaveValue(token);
      expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
      await panel.getByRole('button', { name: 'Hide runner token' }).click();
      await expect(panel.getByText(/Registration blocked:/)).toHaveCount(0);
      blocked = true;
      await panel.getByRole('button', { name: 'Refresh runners' }).click();
      await expect(panel.getByText('Registration blocked: its original authorisation is no longer valid. Revoke it and register a replacement if needed.')).toBeVisible();
      await expect(panel.getByLabel('Runner token')).toHaveCount(0);
      await expect(panel.getByText('Tags: Build-GPU, ue.5 · Tagged jobs only')).toBeVisible();
      await panel.getByRole('button', { name: `Revoke ${runner.name}` }).click();
      await panel.getByRole('button', { name: 'Confirm runner revocation' }).click();
      await expect(panel.getByText('No active runner registrations.')).toBeVisible();
    }
  });
}

test('repository administrator opts in and out, then submits a manual pipeline with exact branch pin and tags', async ({ page, context, baseURL }, info) => {
  test.skip(info.project.name !== 'preview', 'Uses intercepted API contracts against the SourceLab frontend.');
  if (!baseURL) throw new Error('Preview URL is required');
  await context.addCookies([{ name: 'sourcelab_csrf', value: csrf, url: baseURL }]);
  await routeCommon(page);
  await page.route(`${api}/ci-shared-runners`, (route) => route.fulfill({ json: [] }));
  const instance = { id: uuid('98'), scope: 'instance', scope_id: '', active: false };
  const group = { id: uuid('99'), scope: 'access_group', scope_id: team.id, active: true };
  let grants: (typeof instance)[] = [instance];
  await page.route(`${api}/ci-shared-runner-grants**`, (route) => {
    const request = route.request();
    if (request.method() === 'GET') return route.fulfill({ json: {
      grants, available_access_groups: [{ id: team.id, name: team.name, team_id: org.id }],
    } });
    expect(request.headers()['x-csrf-token']).toBe(csrf);
    if (request.method() === 'DELETE') {
      expect(request.url()).toContain(`/${group.id}`);
      grants = grants.filter((item) => item.id !== group.id);
      return route.fulfill({ status: 204 });
    }
    expect(request.postDataJSON()).toEqual({ scope: 'access_group', scope_id: team.id });
    grants = [...grants, group];
    return route.fulfill({ status: 201, json: group });
  });
  await page.route(`${api}/branch-catalog`, (route) => route.fulfill({ json: { branches: [branch], default_id: branch.id, can_publish: true } }));
  await page.route(`${api}/branches/*/tip?*`, (route) => route.fulfill({ json: {
    revision: branch.revision, summary: 'Native revision', committed_at: org.created_at,
  } }));
  const run = {
    id: uuid('a1'), repository_id: repo.id, branch_id: branch.id, revision: branch.revision,
    state: 'queued', attempts: 0, created_at: 1799990000, finished_at: 0, executor: 'kubernetes',
  };
  let queued = false;
  await page.route(`${api}/ci-pipeline-history`, (route) => route.fulfill({ json: { items: queued ? [run] : [] } }));
  await page.route(`${api}/ci-pipelines`, (route) => {
    const request = route.request();
    expect(request.method()).toBe('POST');
    expect(request.headers()['x-csrf-token']).toBe(csrf);
    expect(request.postDataJSON()).toEqual({ branch_id: branch.id, revision: branch.revision, tags: ['GPU', 'gpu'], executor: 'kubernetes' });
    queued = true;
    return route.fulfill({ status: 201, json: run });
  });

  await page.goto(`${origin}/settings/runners`);
  await expect(page.getByText('Inactive · no jobs can be claimed')).toBeVisible();
  const panel = page.getByRole('region', { name: 'Shared runner access' });
  await panel.getByLabel('Runner scope').selectOption(team.id);
  await panel.getByRole('button', { name: 'Authorise runners' }).click();
  await expect(panel.getByRole('status')).toHaveText(`Access group: ${team.name} authorised.`);
  await panel.getByRole('button', { name: `Remove access for Access group: ${team.name}` }).click();
  await panel.getByRole('button', { name: 'Confirm removal' }).click();
  await expect(panel.getByRole('status')).toHaveText(`Access for Access group: ${team.name} removed.`);
  await page.goto(`${origin}/pipelines`);
  await expect(page.getByText(branch.revision, { exact: true })).toBeVisible();
  await page.getByRole('combobox', { name: 'Executor', exact: true }).selectOption('kubernetes');
  await page.getByLabel('Runner tags (optional)').fill('GPU, gpu');
  await page.getByRole('button', { name: 'Run pipeline', exact: true }).click();
  await expect(page.getByText('Pipeline queued.')).toBeVisible();
  await expect(page.getByText('Executor: Kubernetes')).toBeVisible();
});

test('non-admin browsing cannot load registry APIs', async ({ page }, info) => {
  test.skip(info.project.name !== 'preview', 'Uses intercepted API contracts against the SourceLab frontend.');
  await routeCommon(page, false);
  let calls = 0;
  await page.route('**/ci-shared-runner*', (route) => { calls++; return route.fulfill({ status: 403 }); });
  await page.goto('/admin/runners');
  await expect(page.getByRole('alert')).toHaveText('Only an instance administrator can manage instance runners.');
  await page.goto(`${origin}/settings/runners`);
  await expect(page.getByText('Repository administrator required', { exact: true })).toBeVisible();
  await page.goto(`/dashboard/directory?view=team&id=${org.id}`);
  await expect(page.getByRole('heading', { name: org.name })).toBeVisible();
  await expect(page.getByRole('button', { name: 'Access groups', exact: true })).toHaveCount(0);
  expect(calls).toBe(0);
});
