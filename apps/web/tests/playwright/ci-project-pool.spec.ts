import { expect, type Page, test } from './fixture';

const repo = {
  id: '00000000-0000-4000-8000-000000000051', project_id: '00000000-0000-4000-8000-000000000050',
  owner: 'river', slug: 'renderer', description: '', visibility: 'private', archived: false,
  issues_enabled: true, pulls_enabled: true, provisioning_state: 'active',
  lore_remote_name: 'river/renderer', lore_remote_url: 'lores://example.test/river/renderer', created_at: '2026-12-01T00:00:00Z',
};
const user = { id: '00000000-0000-4000-8000-000000000053', username: 'river', email: 'river@example.test' };
const repoHref = '/river/renderer';
const api = `**/api/v1/repos/${repo.id}`;
const csrf = 'project-pool-browser-fixture';
const a = { id: 'a'.repeat(32), name: 'main', category: '', revision: 'c'.repeat(64), current: true };
const b = { id: 'b'.repeat(32), name: 'test', category: 'release', revision: 'd'.repeat(64), current: false };
const runner = {
  id: '00000000-0000-4000-8000-000000000054', repository_id: repo.id, native_repository_id: 'e'.repeat(32),
  name: 'Studio build host', expires_at: 1800000000,
};
const run = {
  id: '00000000-0000-4000-8000-000000000055', repository_id: repo.id, runner_id: undefined, attempts: 0,
  branch_id: b.id, revision: b.revision, state: 'queued', created_at: 1799990000, finished_at: 0,
};
const token = `sl_pool_runner_${runner.id}.fixture`;

async function routeRepository(page: Page, admin: boolean) {

  await page.route('**/api/v1/auth/me', (route) => route.fulfill({ json: { user } }));
  await page.route('**/api/v1/instance', (route) => route.fulfill({ json: {
    name: 'SourceLab', allow_public_registration: true, default_repository_visibility: 'private',
  } }));
  await page.route('**/api/v1/repos/by-path/river/renderer', (route) => route.fulfill({ json: repo }));
  await page.route(`${api}/settings*`, (route) => admin ? route.fulfill({ json: {
    repository: repo, owner: user, collaborators: [], default_branch_supported: true,
    storage: { storage_bytes: 0, revision_count: 0, latest_revision: '', stats_available: false },
  } }) : route.fulfill({ status: 403, json: { error: 'Repository administrator required' } }));
  await page.route(`${api}/permissions`, (route) => route.fulfill({ json: {
    can_view: true, can_write: true, can_admin: admin, can_create_issue: true,
    archived: false, issues_enabled: true, pulls_enabled: true,
  } }));
  await page.route(`${api}/ci-shared-runners`, (route) => route.fulfill({ json: [] }));
  await page.route(`${api}/ci-shared-runner-grants`, (route) => route.fulfill({ json: { grants: [], available_access_groups: [] } }));
  await page.route(`${api}/open-counts`, (route) => route.fulfill({ json: { open_issues: 0, open_pull_requests: 0 } }));
  await page.route('**/api/v1/user/work/recent', (route) => route.fulfill({ status: 204 }));
}

for (const { width, theme, cache } of [{ width: 390, theme: 'dark', cache: false }, { width: 1440, theme: 'light', cache: false }, { width: 390, theme: 'dark', cache: true }] as const) {
  test(`production surface registers a project runner and separately runs a pinned pipeline at ${width}px (${theme}${cache ? ' with a cache plan' : ''})`, async ({ page, context, baseURL }) => {
    if (!baseURL) throw Error('Preview URL is required');
    await page.setViewportSize({ width, height: 860 });
    await page.emulateMedia({ colorScheme: theme });
    await context.addCookies([{ name: 'sourcelab_csrf', value: csrf, url: baseURL }]);
    await routeRepository(page, true);

    let active = false;
    let runState = '';
    let dispatchPaused = true;
    let failQueue = true;
    let branchReads = 0;
    let parallelRequested = false;
    await page.route(`${api}/ci-pool-runners**`, (route) => {
      const req = route.request();
      if (req.method() === 'GET') return route.fulfill({ json: active ? [runner] : [] });
      expect(req.headers()['x-csrf-token']).toBe(csrf);
      if (req.method() === 'DELETE') {
        expect(new URL(req.url()).pathname).toBe(`/api/v1/repos/${repo.id}/ci-pool-runners/${runner.id}`);
        active = false;
        return route.fulfill({ status: 204 });
      }
      expect(req.postDataJSON()).toEqual({ name: runner.name, expires_in_days: 90 });
      active = true;
      return route.fulfill({ status: 201, json: { ...runner, token } });
    });
    await page.route(`${api}/ci-pipeline-history`, (route) => route.fulfill({ json: { dispatch_paused: dispatchPaused, items: runState ? [{
      ...run, ...(parallelRequested ? { parallel: true, executor: 'docker', ...(cache ? { cache: true } : {}) } : {}), state: runState, runner_id: runState === 'success' ? runner.id : undefined,
      attempts: runState === 'success' ? 1 : 0, finished_at: runState === 'success' ? run.created_at + 30 : 0,
    }] : [] } }));
    let scheduled = false;
    let paused = false;
    let instancePaused = false;
    let requiresScheduledApproval = false;
    let scheduleFailure = 0;
    const pendingSchedule = { branch_id: b.id, interval_minutes: 30, next_at: run.created_at + 1800, last_at: 0, parallel: true, ...(cache ? { cache: true } : {}) };
    await page.route(`${api}/ci-pipeline-schedule`, (route) => {
      const request = route.request();
      const approvalResult = requiresScheduledApproval ? { last_result: 'approval_required', last_at: run.created_at } : {};
      const policy = instancePaused ? { instance_paused: true } : {};
      if (request.method() === 'GET') {
        return route.fulfill({ json: scheduled ? { ...pendingSchedule, ...approvalResult, ...policy, paused } : null });
      }
      expect(request.headers()['x-csrf-token']).toBe(csrf);
      if (scheduleFailure) return route.fulfill({ status: scheduleFailure, json: { error: 'Schedule request rejected' } });
      if (request.method() === 'PUT') {
        expect(request.postDataJSON()).toEqual({ branch_id: b.id, interval_minutes: 30, parallel: true, cache });
        scheduled = true;
        return route.fulfill({ json: { ...pendingSchedule, ...policy } });
      }
      if (request.method() === 'PATCH') {
        expect(scheduled).toBe(true);
        expect(request.postDataJSON()).toEqual({ paused: !paused });
        paused = !paused;
        return route.fulfill({ json: { ...pendingSchedule, ...approvalResult, ...policy, paused } });
      }
      expect(request.method()).toBe('DELETE');
      scheduled = false;
      return route.fulfill({ status: 204 });
    });
    await page.route(`${api}/ci-pipelines`, (route) => {
      const req = route.request();
      expect(req.headers()['x-csrf-token']).toBe(csrf);
      expect(req.postDataJSON()).toEqual({ branch_id: b.id, revision: b.revision, ...(parallelRequested ? { executor: 'docker', parallel: true, ...(cache ? { cache: true } : {}) } : {}) });
      if (failQueue) {
        failQueue = false;
        return route.fulfill({ status: 422, json: { error: 'could not verify this revision on the active native branch' } });
      }
      runState = 'queued';
      return route.fulfill({ status: 201, json: { ...run, ...(parallelRequested ? { executor: 'docker', parallel: true, ...(cache ? { cache: true } : {}) } : {}) } });
    });
    let jobStatusFailure = 0;
    let liveLogAvailable = true;
    await page.route(`${api}/ci-pipelines/${run.id}/jobs`, (route) => {
      expect(route.request().method()).toBe('GET');
      if (jobStatusFailure) return route.fulfill({ status: jobStatusFailure, json: { error: 'Job status request rejected.' } });
      return route.fulfill({ json: { id: run.id, jobs: [
        { name: 'Build', stage: 0, stage_name: 'build', state: 'passed', attempts: 1, log_available: true, artifact_available: true, ...(cache ? { cache_enabled: true } : {}) },
        { name: 'Assets', stage: 0, stage_name: 'build', state: 'passed', attempts: 1 },
        { name: 'Verify', stage: 1, stage_name: 'test', needs: ['Build'], state: 'running', attempts: 1, ...(liveLogAvailable ? { live_log_available: true } : {}) },
        { name: 'Package', stage: 1, stage_name: 'test', needs: ['Verify'], state: 'queued', attempts: 0 },
      ] } });
    });
    let liveLogReads = 0;
    await page.route(`${api}/ci-pipelines/${run.id}/jobs/Verify/output/live-log`, (route) => {
      expect(route.request().method()).toBe('GET');
      liveLogReads++;
      return liveLogReads === 1
        ? route.fulfill({ contentType: 'text/plain', body: '<em>still building</em>\n' })
        : route.fulfill({ status: 403, json: { error: 'access removed' } });
    });
    await page.route(`${api}/branch-catalog`, (route) => {
      branchReads++;
      return route.fulfill({ json: { branches: [a, b], default_id: a.id, can_publish: true } });
    });
    await page.route(`${api}/branches/*/tip?*`, (route) => {
      const url = new URL(route.request().url());
      const branch = url.pathname.includes(b.id) ? b : a;
      expect(url.searchParams.get('revision')).toBe(branch.revision);
      return route.fulfill({ json: { revision: branch.revision, summary: 'Saved native revision', committed_at: repo.created_at } });
    });

    let planReads = 0;
    await page.route(`${api}/ci-pipeline-plan?*`, (route) => {
      const params = new URL(route.request().url()).searchParams;
      expect(route.request().method()).toBe('GET');
      expect(params.get('branch')).toBe(b.id);
      expect(params.get('revision')).toBe(b.revision);
      planReads++;
      if (planReads === 1) return route.fulfill({ status: 422, json: { error: 'The definition has a dependency cycle.' } });
      return route.fulfill({ json: { branch_id: b.id, revision: b.revision, version: cache && planReads >= 2 ? 3 : 2, jobs: [
        { name: 'compile', stage: 'build', needs: [], step_count: 1, ...(cache && planReads >= 2 ? { cache_enabled: true } : {}) },
        { name: 'checks', stage: 'test', needs: ['compile'], step_count: 2 },
      ] } });
    });

    let capacity = 0;
    let denyCapacitySave = false;
    await page.route(`${api}/ci-concurrency`, (route) => {
      const request = route.request();
      if (request.method() === 'GET') return route.fulfill({ json: { max_active: capacity } });
      expect(request.method()).toBe('PUT');
      expect(request.headers()['x-csrf-token']).toBe(csrf);
      if (denyCapacitySave) return route.fulfill({ status: 403, json: { error: 'Repository administration required.' } });
      const change = request.postDataJSON();
      if (change.expected_max_active !== capacity) return route.fulfill({ status: 409, json: { error: 'The CI concurrency limit changed since you loaded it. Reload the current limit before saving.' } });
      expect(change).toEqual({ max_active: 2, expected_max_active: 1 });
      capacity = change.max_active;
      return route.fulfill({ json: { max_active: capacity } });
    });
    await page.goto(`${repoHref}/settings/runners`);
    const navigation = page.getByRole('navigation', { name: 'Repository navigation' });
    const mobileMenu = page.getByRole('button', { name: /^Repository menu, current section:/ });
    if (width === 390) {
      await expect(mobileMenu).toHaveAccessibleName('Repository menu, current section: Settings / Runners');
      await mobileMenu.click();
    }
    await expect(navigation.getByRole('link', { name: 'Runners', exact: true })).toHaveAttribute('aria-current', 'page');
    if (width === 390) await mobileMenu.click();
    await expect(page.getByText('No active project runner registrations.')).toBeVisible();
    await page.getByRole('button', { name: 'Manage concurrency limit' }).click();
    const concurrency = page.getByRole('region', { name: 'Repository CI concurrency' });
    const limit = concurrency.getByLabel('Maximum active jobs');
    await expect(limit).toHaveValue('0');
    capacity = 1; // A second administrator lowered the limit after this page loaded.
    await limit.fill('2');
    await concurrency.getByRole('button', { name: 'Save concurrency limit' }).click();
    await expect(concurrency.getByRole('alert')).toContainText('changed since you loaded it');
    await expect(limit).toHaveValue('2');
    await expect(concurrency.getByRole('button', { name: 'Save concurrency limit' })).toBeDisabled();
    expect(capacity).toBe(1);
    await concurrency.getByRole('button', { name: 'Discard edit and reload current limit' }).click();
    await expect(limit).toHaveValue('1');
    await limit.fill('2');
    await concurrency.getByRole('button', { name: 'Save concurrency limit' }).click();
    await expect(concurrency.getByRole('status')).toHaveText('Repository CI concurrency saved.');
    expect(capacity).toBe(2);
    denyCapacitySave = true;
    await limit.fill('1');
    await concurrency.getByRole('button', { name: 'Save concurrency limit' }).click();
    await expect(concurrency.getByRole('alert')).toHaveText('Repository administration required.');
    await expect(limit).toHaveCount(0);
    await page.getByRole('button', { name: 'Hide concurrency limit' }).click();

    await expect(page.getByRole('combobox', { name: 'Branch', exact: true })).toHaveCount(0);
    expect(branchReads).toBe(0);
    await page.getByRole('region', { name: 'Legacy project runners' }).getByLabel('Runner name').fill(runner.name);
    await page.getByRole('button', { name: 'Register runner' }).click();
    await expect(page.getByLabel('Runner token', { exact: true })).toHaveValue(token);
    await expect(page.getByText('trigger = "server_pool_jobs"')).toBeVisible();
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
    await page.getByRole('button', { name: 'Hide runner token' }).click();
    await expect(page.getByLabel('Runner token', { exact: true })).toHaveCount(0);

    if (width === 390) await mobileMenu.click();
    await navigation.getByRole('link', { name: 'Pipelines', exact: true }).click();
    await expect(page.getByRole('heading', { name: 'Pipelines', exact: true })).toBeVisible();
    await page.getByRole('button', { name: 'Manage pipeline schedule' }).click();
    const schedule = page.getByRole('region', { name: 'Pipeline schedule' });
    await schedule.getByLabel('Scheduled branch').selectOption(b.id);
    await schedule.getByLabel('Interval in minutes').fill('30');
    const scheduledParallel = schedule.getByRole('checkbox', { name: 'Run scheduled jobs in parallel' });
    const scheduledCache = schedule.getByRole('checkbox', { name: 'Use version 3 job caches' });
    await expect(scheduledCache).toBeDisabled();
    await scheduledParallel.check();
    await expect(scheduledCache).not.toBeChecked();
    await scheduledCache.check();
    await scheduledParallel.uncheck();
    await expect(scheduledCache).not.toBeChecked();
    await expect(scheduledCache).toBeDisabled();
    await scheduledParallel.check();
    if (cache) await scheduledCache.check();
    await schedule.getByRole('button', { name: 'Save schedule' }).click();
    await expect(schedule.getByRole('status')).toHaveText('Pipeline schedule saved.');
    await expect(schedule.getByText('Next run:', { exact: false })).toBeVisible();
    expect(scheduled).toBe(true);
    requiresScheduledApproval = true;
    await schedule.getByRole('button', { name: 'Refresh schedule' }).click();
    await expect(schedule.getByText('Last attempt: This revision requires deployment approval. Queue it manually as a parallel pipeline.')).toBeVisible();
    await expect(schedule.getByRole('checkbox', { name: 'Run scheduled jobs in parallel' })).toBeChecked();
    await expect(scheduledCache).toBeChecked({ checked: cache });
    await expect(scheduledCache).toBeEnabled();
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
    await expect(schedule.getByText('Next run:', { exact: false })).toBeVisible();
    const pause = schedule.getByRole('button', { name: 'Pause schedule', exact: true });
    const resume = schedule.getByRole('button', { name: 'Resume schedule', exact: true });
    await schedule.getByLabel('Interval in minutes').fill('45');
    await pause.press('Enter');
    await expect(resume).toBeFocused();
    await expect(schedule.getByRole('status')).toHaveText('Pipeline schedule paused. Existing runs are unchanged.');
    await expect(schedule.getByText('Next run:', { exact: false })).toHaveCount(0);
    await expect(schedule.getByText('Last attempt:', { exact: false })).toBeVisible();
    await expect(schedule.getByLabel('Interval in minutes')).toHaveValue('45');
    await expect(scheduledCache).toBeChecked({ checked: cache });
    expect(paused).toBe(true);
    await resume.click();
    await expect(schedule.getByRole('status')).toHaveText('Pipeline schedule resumed.');
    await expect(schedule.getByText('Next run:', { exact: false })).toBeVisible();
    expect(paused).toBe(false);

    instancePaused = true;
    const localPause = schedule.getByText('Schedule paused for this repository.', { exact: true });
    const instancePause = schedule.getByText('Instance policy pauses new scheduled runs. Existing runs are unchanged.', { exact: true });
    const nextRun = schedule.getByText('Next run:', { exact: false });
    const refreshSchedule = schedule.getByRole('button', { name: 'Refresh schedule' });
    await refreshSchedule.click();
    await expect(instancePause).toBeVisible();
    await expect(localPause).toHaveCount(0);
    await expect(nextRun).toHaveCount(0);
    await pause.click();
    await expect(localPause).toBeVisible();
    await expect(instancePause).toBeVisible();
    await expect(nextRun).toHaveCount(0);
    await resume.click();
    await expect(schedule.getByRole('status')).toHaveText('Repository schedule resumed. Instance policy still pauses new scheduled runs.');
    await expect(localPause).toHaveCount(0);
    await expect(instancePause).toBeVisible();
    await expect(nextRun).toHaveCount(0);
    instancePaused = false;
    await refreshSchedule.click();
    await expect(nextRun).toBeVisible();
    await expect(instancePause).toHaveCount(0);
    await schedule.getByLabel('Interval in minutes').fill('30');
    const editSchedule = schedule.getByRole('button', { name: cache ? 'Save schedule' : 'Remove schedule' });
    scheduleFailure = 503;
    await editSchedule.click();
    await expect(schedule.getByRole('alert')).toHaveText('Schedule request rejected');
    await expect(schedule.getByText('Next run:', { exact: false })).toBeVisible();
    await expect(editSchedule).toBeEnabled();

    scheduleFailure = width === 390 ? 401 : 403;
    await editSchedule.click();
    await expect(schedule.getByRole('alert')).toHaveText('Schedule request rejected');
    await expect(schedule.getByText('Next run:', { exact: false })).toHaveCount(0);
    await expect(schedule.getByText('Last attempt:', { exact: false })).toHaveCount(0);
    await expect(schedule.getByRole('button', { name: 'Save schedule' })).toHaveCount(0);
    await expect(schedule.getByRole('button', { name: 'Remove schedule' })).toHaveCount(0);
    expect(scheduled).toBe(true);
    scheduleFailure = 0;
    await schedule.getByRole('button', { name: 'Retry loading schedule' }).click();
    await expect(schedule.getByRole('alert')).toHaveCount(0);
    await expect(schedule.getByText('Next run:', { exact: false })).toBeVisible();

    await schedule.getByRole('button', { name: 'Remove schedule' }).click();
    await expect(schedule.getByRole('status')).toHaveText('Pipeline schedule removed. Existing runs are unchanged.');
    expect(scheduled).toBe(false);
    await page.getByRole('button', { name: 'Hide pipeline schedule' }).click();
    const dispatchNotice = page.getByText('New runner assignments are paused by instance policy.', { exact: false });
    await expect(dispatchNotice).toBeVisible();
    dispatchPaused = false;
    await page.getByRole('button', { name: 'Refresh pipelines' }).click();
    await expect(dispatchNotice).toHaveCount(0);
    await expect(page.getByRole('combobox', { name: 'Branch', exact: true })).toHaveValue(a.id);
    await page.getByRole('combobox', { name: 'Branch', exact: true }).selectOption(b.id);
    await expect(page.getByText(b.revision, { exact: true })).toBeVisible();
    const preview = page.getByRole('region', { name: 'Pipeline plan' });
    expect(planReads).toBe(0);
    await preview.getByRole('button', { name: 'Preview pipeline plan' }).click();
    await expect(preview.getByRole('alert')).toHaveText('The definition has a dependency cycle.');
    await preview.getByRole('button', { name: 'Retry validation' }).click();
    await expect(preview.getByRole('status')).toContainText('Nothing was queued or run.');
    await expect(preview.getByRole('list', { name: 'test jobs' })).toContainText('Needs compile');
    if (cache) {
      await expect(preview.getByText('Cache enabled')).toBeVisible();
      await expect(page.getByRole('button', { name: 'Run pipeline', exact: true })).toBeDisabled();
    }
    expect(runState).toBe('');
    await page.getByRole('combobox', { name: 'Branch', exact: true }).selectOption(a.id);
    await expect(page.getByText(a.revision, { exact: true })).toBeVisible();
    await expect(preview.getByRole('list', { name: 'Pipeline stages' })).toHaveCount(0);
    await page.getByRole('combobox', { name: 'Branch', exact: true }).selectOption(b.id);
    await expect(page.getByText(b.revision, { exact: true })).toBeVisible();
    const parallelChoice = page.getByRole('checkbox', { name: 'Run jobs in parallel' });
    await expect(parallelChoice).not.toBeChecked();
    const button = page.getByRole('button', { name: 'Run pipeline', exact: true });
    await expect(button).toBeEnabled();
    await button.click();
    await expect(page.getByRole('alert')).toContainText('could not verify this revision');
    await button.click();
    const history = page.getByRole('list', { name: 'Recent pipelines' });
    await expect(history.getByText('Queued', { exact: true })).toBeVisible();
    runState = 'success';
    await page.getByRole('button', { name: 'Refresh pipelines' }).click();
    await expect(history.getByText('Passed', { exact: true })).toBeVisible();
    await expect(history.getByRole('link', { name: `Open revision ${b.revision}` })).toHaveAttribute('href', `${repoHref}?branch=${b.id}&revision=${b.revision}`);
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
    if (cache) {
      await preview.getByRole('button', { name: 'Preview pipeline plan' }).click();
      await expect(preview.getByText('Cache enabled')).toBeVisible();
      await expect(button).toBeDisabled();
    }
    await parallelChoice.check();
    parallelRequested = true;
    await button.click();
    await expect(history.getByText(cache ? 'Parallel jobs with cache' : 'Parallel jobs', { exact: false })).toBeVisible();
    await expect(history.getByText('Executor: Docker', { exact: true })).toBeVisible();
    await history.getByRole('button', { name: 'View jobs' }).click();
    const jobStates = history.getByRole('region', { name: 'Pipeline jobs' });
    await expect(jobStates.getByText('Build · Passed')).toBeVisible();
    await expect(jobStates.getByText('Verify · Running')).toBeVisible();
    await expect(jobStates.getByText('Needs Build')).toBeVisible();
    const cacheLabels = jobStates.getByText('Cache enabled', { exact: false });
    await expect(cacheLabels).toHaveCount(cache ? 1 : 0);
    if (cache) await expect(jobStates.getByRole('listitem').filter({ hasText: 'Build · Passed' })).toContainText('Cache enabled');
    await jobStates.getByRole('button', { name: 'View dependency graph' }).click();
    const graph = jobStates.getByRole('region', { name: 'Job dependency graph' });
    await expect(graph.getByText('Depends on: None')).toBeVisible();
    await expect(graph.getByRole('button', { name: /Cache enabled/ })).toHaveCount(cache ? 1 : 0);
    if (cache) await expect(graph.getByRole('button', { name: 'Build · Passed · Cache enabled', exact: true })).toBeVisible();
    await graph.getByRole('button', { name: 'Verify · Running' }).press('Enter');
    await expect(graph.getByRole('button', { name: 'Verify · Running' })).toHaveAttribute('aria-pressed', 'true');
    await expect(graph.getByText('Depends on: Build, Assets')).toBeVisible();
    await expect(graph.getByText('Required by: Package')).toBeVisible();
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
    await jobStates.getByRole('button', { name: 'Hide dependency graph' }).click();
    await expect(graph).toHaveCount(0);
    await expect(jobStates.getByRole('link', { name: 'Open log' })).toHaveAttribute('href', `/api/v1/repos/${repo.id}/ci-pipelines/${run.id}/jobs/Build/output/log`);
    await expect(jobStates.getByRole('link', { name: 'Download artifacts' })).toHaveAttribute('download', '');

    expect(liveLogReads).toBe(0);
    await jobStates.getByRole('button', { name: 'View live log' }).click();
    const liveLog = jobStates.getByRole('region', { name: 'Verify live log' });
    await expect(liveLog).toHaveText('<em>still building</em>');
    await expect(liveLog.locator('em')).toHaveCount(0);
    await expect(jobStates.getByText('Could not read the live job log.')).toBeVisible({ timeout: 10_000 });
    await expect(liveLog).toHaveCount(0);
    await jobStates.getByRole('button', { name: 'Hide live log' }).click();
    liveLogAvailable = false;
    await jobStates.getByRole('button', { name: 'Refresh job status' }).click();
    await expect(jobStates.getByText('Verify · Running')).toBeVisible();
    await expect(jobStates.getByRole('button', { name: 'View live log' })).toHaveCount(0);
    await expect(jobStates.getByRole('link', { name: 'Open log' })).toBeVisible();
    await expect(jobStates.getByRole('link', { name: 'Download artifacts' })).toBeVisible();
    liveLogAvailable = true;
    jobStatusFailure = 503;
    await jobStates.getByRole('button', { name: 'Refresh job status' }).click();
    await expect(jobStates.getByRole('alert')).toContainText('Job status request rejected.');
    await expect(jobStates.getByRole('status')).toContainText('Showing last verified job status');
    await expect(jobStates.getByText('Verify · Running')).toBeVisible();
    await expect(jobStates.getByRole('link', { name: 'Open log' })).toHaveCount(0);
    await expect(jobStates.getByRole('button', { name: 'View live log' })).toHaveCount(0);
    await expect(jobStates.getByRole('link', { name: 'Download artifacts' })).toHaveCount(0);
    jobStatusFailure = 0;
    await jobStates.getByRole('button', { name: 'Retry job status' }).click();
    await expect(jobStates.getByRole('alert')).toHaveCount(0);
    await expect(jobStates.getByRole('link', { name: 'Open log' })).toBeVisible();

    jobStatusFailure = cache ? 404 : width === 390 ? 401 : 403;
    await jobStates.getByRole('button', { name: 'Refresh job status' }).click();
    await expect(jobStates.getByRole('alert')).toContainText('Job status request rejected.');
    await expect(jobStates.getByText('Verify · Running')).toHaveCount(0);
    await expect(cacheLabels).toHaveCount(0);
    await expect(jobStates.getByText('Showing last verified job status', { exact: false })).toHaveCount(0);
    await expect(jobStates.getByRole('link', { name: 'Open log' })).toHaveCount(0);
    jobStatusFailure = 0;
    await jobStates.getByRole('button', { name: 'Retry job status' }).click();
    await expect(jobStates.getByText('Verify · Running')).toBeVisible();
    await history.getByRole('button', { name: 'Hide jobs' }).click();
    await expect(jobStates).toHaveCount(0);


    await page.getByRole('link', { name: 'runner', exact: true }).click();
    await expect(page.getByLabel('Runner token', { exact: true })).toHaveCount(0);
    await page.getByRole('button', { name: `Revoke ${runner.name}` }).click();
    await page.getByRole('button', { name: 'Cancel', exact: true }).click();
    expect(active).toBe(true);
    await page.getByRole('button', { name: `Revoke ${runner.name}` }).click();
    await page.getByRole('button', { name: 'Confirm runner revocation' }).click();
    await expect(page.getByText('No active project runner registrations.')).toBeVisible();
    expect(active).toBe(false);
  });
}

test('production surface denies CI management to a non-admin on a direct visit', async ({ page }) => {
  await routeRepository(page, false);
  for (const route of ['pipelines', 'settings/runners']) {
    await page.goto(`${repoHref}/${route}`);
    await expect(page.getByRole('alert')).toContainText('Repository administrator required');
    await expect(page.getByRole('navigation', { name: 'Repository navigation' }).getByRole('link', { name: 'Pipelines', exact: true })).toHaveCount(0);
    await expect(page.getByRole('button', { name: 'Run pipeline', exact: true })).toHaveCount(0);
    await expect(page.getByRole('button', { name: 'Register runner' })).toHaveCount(0);
  }
});

test('cancels queued and running pipelines from history', async ({ page, context, baseURL }) => {
  if (!baseURL) throw Error('Preview URL is required');
  await page.setViewportSize({ width: 390, height: 850 });
  await context.addCookies([{ name: 'sourcelab_csrf', value: csrf, url: baseURL }]);
  await routeRepository(page, true);
  const runningId = '00000000-0000-4000-8000-000000000056';
  const doneId = '00000000-0000-4000-8000-000000000057';
  let rows = [
    run,
    { ...run, id: runningId, state: 'running', attempts: 1, runner_id: runner.id },
    { ...run, id: doneId, state: 'success', attempts: 1, finished_at: 1799990100 },
  ];
  let requests = 0;
  await page.route(`${api}/ci-pipeline-history`, (route) => route.fulfill({ json: { items: rows } }));
  await page.route(`${api}/ci-pipelines/*/cancel`, (route) => {
    const request = route.request();
    expect(request.method()).toBe('POST');
    expect(request.headers()['x-csrf-token']).toBe(csrf);
    const id = new URL(request.url()).pathname.split('/').at(-2);
    const chosen = rows.find((item) => item.id === id);
    if (!chosen) throw Error('Unexpected pipeline ID');
    requests++;
    const cancelled = { ...chosen, state: 'cancelled', finished_at: 1799990200 };
    rows = rows.map((item) => item.id === id ? cancelled : item);
    return route.fulfill({ json: cancelled });
  });

  await page.goto(`${repoHref}/pipelines`);
  const history = page.getByRole('region', { name: 'Pipeline history' });
  const queued = history.getByRole('listitem').filter({ hasText: 'Attempts 0' });
  const running = history.getByRole('listitem').filter({ hasText: 'Running' });
  const finished = history.getByRole('listitem').filter({ hasText: 'Passed' });
  await expect(finished).toBeVisible();
  await expect(finished.getByRole('button', { name: 'Cancel pipeline' })).toHaveCount(0);
  await queued.getByRole('button', { name: 'Cancel pipeline' }).click();
  await queued.getByRole('button', { name: 'Keep pipeline' }).click();
  expect(requests).toBe(0);
  await queued.getByRole('button', { name: 'Cancel pipeline' }).click();
  await queued.getByRole('button', { name: 'Confirm cancellation' }).click();
  await expect(queued.getByText('Cancelled', { exact: true })).toBeVisible();
  await running.getByRole('button', { name: 'Cancel pipeline' }).click();
  await running.getByRole('button', { name: 'Confirm cancellation' }).click();
  await expect(history.getByRole('status')).toContainText('when it next checks in');
  await expect(history.getByText('Cancelled', { exact: true })).toHaveCount(2);
  expect(requests).toBe(2);
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(390);
  await page.reload();
  await expect(history.getByText('Cancelled', { exact: true })).toHaveCount(2);
  await expect(history.getByRole('button', { name: 'Cancel pipeline' })).toHaveCount(0);
});

test('pages pipeline history without losing the continuation after a refresh', async ({ page }) => {
  await routeRepository(page, true);
  let newest = 30;
  await page.route(`${api}/ci-pipeline-history**`, (route) => {
    const cursor = new URL(route.request().url()).searchParams.get('before');
    const count = cursor ? 5 : 30;
    const first = cursor ? 5 : newest;
    const items = Array.from({ length: count }, (_, index) => {
      const sequence = first - index;
      return { ...run, id: `00000000-0000-4000-8000-${String(sequence).padStart(12, '0')}`,
        revision: sequence.toString(16).padStart(64, '0'), state: 'success', finished_at: run.created_at + 1 };
    });
    if (cursor) expect(cursor).toBe('older-key');
    return route.fulfill({ json: { items, ...(cursor ? {} : { next_before: 'older-key' }) } });
  });
  await page.goto(`${repoHref}/pipelines`);
  const pagination = page.getByRole('navigation', { name: 'Pipeline history pages' });
  const history = page.getByRole('list', { name: 'Recent pipelines' });
  await expect(history.getByRole('listitem')).toHaveCount(30);
  await expect(pagination.getByRole('button', { name: 'Newer pipelines' })).toBeDisabled();
  await pagination.getByRole('button', { name: 'Older pipelines' }).click();
  await expect(pagination.getByText('Page 2')).toBeVisible();
  await expect(history.getByRole('listitem')).toHaveCount(5);
  await expect(pagination.getByRole('button', { name: 'Older pipelines' })).toBeDisabled();
  newest += 1;
  await page.getByRole('button', { name: 'Refresh pipelines' }).click();
  await expect(history.getByRole('listitem')).toHaveCount(5);
  await pagination.getByRole('button', { name: 'Newer pipelines' }).click();
  await expect(history.getByRole('listitem')).toHaveCount(30);
  await expect(history.getByRole('link', { name: `Open revision ${'1f'.padStart(64, '0')}` })).toBeVisible();
});

for (const [width, state] of [[390, 'failure'], [1440, 'cancelled']] as const) {
  test(`production surface: retry keeps the original pipeline pin at ${width}px`, async ({ page, context, baseURL }) => {
    if (!baseURL) throw Error('Preview URL is required');
    await page.setViewportSize({ width, height: 850 });
    await page.emulateMedia({ colorScheme: width === 390 ? 'dark' : 'light' });
    await context.addCookies([{ name: 'sourcelab_csrf', value: csrf, url: baseURL }]);
    await routeRepository(page, true);

    const original = { ...run, state, finished_at: run.created_at + 1, attempts: 1, revision: 'a'.repeat(64), executor: 'docker' };
    const retry = { ...run, id: '00000000-0000-4000-8000-000000000058', revision: original.revision, executor: 'docker', retry_of: original.id };
    let rows: Array<typeof original | typeof retry> = [original];
    let requests = 0;
    await page.route(`${api}/ci-pipeline-history`, (route) => route.fulfill({ json: { items: rows } }));
    await page.route(`${api}/ci-pipelines/${run.id}/retry`, (route) => {
      expect(route.request().method()).toBe('POST');
      expect(route.request().headers()['x-csrf-token']).toBe(csrf);
      expect(route.request().postData()).toBeNull();
      requests++;
      if (requests === 1) return route.fulfill({ status: 422, json: { error: 'Could not verify original revision' } });
      rows = [retry, original];
      return route.fulfill({ status: 201, json: retry });
    });

    await page.goto(`${repoHref}/pipelines`);
    const history = page.getByRole('region', { name: 'Pipeline history' });
    const retryButton = history.getByRole('button', { name: 'Retry pipeline' });
    await retryButton.click();
    await expect(history.getByRole('alert')).toHaveText('Could not verify original revision');
    await expect(history.getByRole('listitem')).toHaveCount(1);
    await retryButton.click();
    await expect(history.getByRole('status')).toHaveText('Retry queued at the original Lore revision.');
    await expect(history.getByRole('listitem')).toHaveCount(2);
    await expect(history.getByRole('link', { name: `Open revision ${original.revision}` })).toHaveCount(2);
    await expect(history.getByText('Retry of')).toBeVisible();
    await expect(retryButton).toHaveCount(1);
    expect(requests).toBe(2);
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
  });
}

for (const width of [390, 1440]) {
  test(`explains why an old pipeline cannot start at ${width}px and lets an admin cancel it`, async ({ page, context, baseURL }) => {
    if (!baseURL) throw Error('Preview URL is required');
    await page.setViewportSize({ width, height: 850 });
    await routeRepository(page, true);
    await context.addCookies([{ name: 'sourcelab_csrf', value: csrf, url: baseURL }]);

    let items = [{ ...run, admission_hold: 'missing_queue_actor' }];
    await page.route(`${api}/ci-pipeline-history`, (route) => route.fulfill({ json: { items } }));
    await page.route(`${api}/branches`, (route) => route.fulfill({ json: [] }));
    await page.route(`${api}/ci-pipelines/${run.id}/cancel`, (route) => {
      expect(route.request().method()).toBe('POST');
      expect(route.request().headers()['x-csrf-token']).toBe(csrf);
      const cancelled = { ...run, state: 'cancelled', finished_at: run.created_at + 3 };
      items = [];
      return route.fulfill({ json: cancelled });
    });
    await page.goto(`${repoHref}/pipelines`);
    const history = page.getByRole('region', { name: 'Pipeline history' });
    await expect(history.getByText(/no recorded queueing administrator/)).toBeVisible();
    await history.getByRole('button', { name: 'Cancel pipeline' }).click();
    await history.getByRole('button', { name: 'Confirm cancellation' }).click();
    await expect(history.getByRole('status')).toHaveText('Pipeline cancelled.');
    await expect(history.getByText(/no recorded queueing administrator/)).toHaveCount(0);
    await expect(history.getByRole('button', { name: 'Retry pipeline' })).toBeVisible();
  });
}

for (const width of [390, 1440]) {
  test(`queues only the previewed deployment plan and lets a second admin approve at ${width}px`, async ({ page, context, baseURL }) => {
    if (!baseURL) throw Error('Preview URL is required');
    const digest = 'e'.repeat(64);
    const approval = { id: '00000000-0000-4000-8000-000000000061', expires_at: run.created_at + 300 };
    let created = false;
    let self = true;
    let approved = false;
    let changed = false;
    await page.setViewportSize({ width, height: 860 });
    await page.emulateMedia({ colorScheme: width === 390 ? 'dark' : 'light' });
    await context.addCookies([{ name: 'sourcelab_csrf', value: csrf, url: baseURL }]);
    await routeRepository(page, true);
    await page.route(`${api}/branch-catalog`, (route) => route.fulfill({ json: { branches: [b], default_id: b.id, can_publish: true } }));
    await page.route(`${api}/branches/*/tip?*`, (route) => route.fulfill({ json: { revision: b.revision, summary: 'Pinned revision', committed_at: repo.created_at } }));
    await page.route(`${api}/ci-pipeline-plan?*`, (route) => route.fulfill({ json: {
      branch_id: b.id, revision: b.revision, version: 2, approval_plan_sha256: digest,
      jobs: [{ name: 'Deploy', stage: 'deploy', needs: [], step_count: 1, requires_approval: true }],
    } }));
    const queued = { ...run, parallel: true, approval_required: true, executor: 'docker' };
    await page.route(`${api}/ci-pipeline-history`, (route) => route.fulfill({ json: { items: created ? [queued] : [] } }));
    await page.route(`${api}/ci-pipelines`, (route) => {
      expect(route.request().postDataJSON()).toEqual({
        branch_id: b.id, revision: b.revision, parallel: true, executor: 'docker', approval_plan_sha256: digest,
      });
      created = true;
      return route.fulfill({ status: 201, json: queued });
    });
    let deploymentStatusFailure = false;
    await page.route(`${api}/ci-pipelines/${run.id}/jobs`, (route) => {
      if (deploymentStatusFailure) return route.fulfill({ status: 503, json: { error: 'Job status request rejected.' } });
      return route.fulfill({ json: {
        id: run.id,
        approval_context: { branch_id: b.id, revision: b.revision, plan_sha256: digest, queued_by_you: self, can_approve: !self },
        jobs: [{ name: 'Deploy', stage: 0, stage_name: 'deploy', requires_approval: true, attempts: 0,
          state: approved ? 'queued' : 'awaiting_approval', ...(approved ? { approval } : {}) }],
      } });
    });
    await page.route(`${api}/ci-pipelines/${run.id}/jobs/Deploy/approval**`, (route) => {
      const req = route.request();
      expect(req.headers()['x-csrf-token']).toBe(csrf);
      if (req.method() === 'DELETE') {
        expect(new URL(req.url()).pathname).toContain(`/Deploy/approval/${approval.id}`);
        approved = false;
        return route.fulfill({ status: 204 });
      }
      expect(req.method()).toBe('PUT');
      expect(req.postDataJSON()).toEqual({ branch_id: b.id, revision: b.revision, plan_sha256: digest });
      if (!changed) {
        changed = true;
        return route.fulfill({ status: 409, json: { error: 'approval requires the current protected Lore branch revision' } });
      }
      approved = true;
      return route.fulfill({ status: 201, json: { approval_id: approval.id, expires_at: approval.expires_at } });
    });
    await page.goto(`${repoHref}/pipelines`);
    await page.getByRole('button', { name: 'Preview pipeline plan' }).click();
    await expect(page.getByText('Requires deployment approval', { exact: false })).toBeVisible();
    await expect(page.getByRole('button', { name: 'Run pipeline', exact: true })).toBeDisabled();
    await page.getByRole('checkbox', { name: 'Run jobs in parallel' }).check();
    await page.getByRole('button', { name: 'Run pipeline', exact: true }).click();
    await page.getByRole('button', { name: 'View jobs' }).click();
    await expect(page.getByText('Another repository administrator must approve this job.')).toBeVisible();
    await expect(page.getByRole('button', { name: 'Approve Deploy' })).toHaveCount(0);
    self = false;
    await page.getByRole('button', { name: 'Refresh job status' }).click();
    const approve = page.getByRole('button', { name: 'Approve Deploy' });
    await expect(approve).toBeVisible();
    deploymentStatusFailure = true;
    await page.getByRole('button', { name: 'Refresh job status' }).click();
    await expect(page.getByRole('status').filter({ hasText: 'Showing last verified job status' })).toBeVisible();
    await expect(page.getByText('Deploy · Awaiting approval')).toBeVisible();
    await expect(approve).toHaveCount(0);
    deploymentStatusFailure = false;
    await page.getByRole('button', { name: 'Retry job status' }).click();
    await approve.click();
    await expect(page.getByRole('alert')).toContainText('approval requires the current protected Lore branch revision');
    await page.getByRole('button', { name: 'Approve Deploy' }).click();
    await expect(page.getByText('Approved until', { exact: false })).toBeVisible();
    await page.getByRole('button', { name: 'Revoke approval for Deploy' }).click();
    await expect(page.getByText('Deploy · Awaiting approval')).toBeVisible();
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
  });
}
