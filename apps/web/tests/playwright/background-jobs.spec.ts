import { expect, test } from './fixture';

for (const width of [1440, 390]) {
  test(`production surface: jobs can be paged and filters reset the cursor at ${width}px`, async ({ page }) => {
    test.skip(test.info().project.name === 'api', 'Browser fixture test');
    await page.setViewportSize({ width, height: 850 });
    await page.emulateMedia({ colorScheme: width === 390 ? 'dark' : 'light' });
    await page.route('**/api/v1/auth/me', (route) => route.fulfill({
      json: { user: { id: '00000000-0000-4000-8000-000000000001', username: 'operator', email: 'operator@example.test', is_admin: true } },
    }));
    const requests: string[] = [];
    let schedulingPaused = false;
    let dispatchPaused = true;
    let readOnly = false;
    let webhookPaused = false;
    let responseStatus = 200;
    const sampledAt = '2026-12-12T03:00:00Z';
    const observationSecond = Date.parse(sampledAt) / 1000;
    const nextRetry = '2026-12-12T05:00:00.000Z';
    await page.route('**/api/v1/admin/background-jobs?*', (route) => {
      const params = new URL(route.request().url()).searchParams;
      requests.push(params.toString());
      if (responseStatus !== 200) {
        return route.fulfill({ status: responseStatus, json: { error: 'request rejected' } });
      }
      const pageTwo = params.get('after') === 'second-ci-page';
      const hasNext = !pageTwo && params.get('queue') === 'ci' && !params.has('q');
      const isSchedule = params.get('queue') === 'pipeline_schedules';
      const id = pageTwo ? 'older-ci-job' : 'first-page-job';
      const job = { id, repository_id: isSchedule ? id : '', repository: isSchedule ? 'schedule-fixture' : '', runner_id: '', state: params.get('state') ?? (isSchedule ? 'not_run' : 'queued'), time_unix: 1700000000, ...(isSchedule && params.has('state') ? { last_decision_unix: 1699998200 } : {}) };
      return route.fulfill({ json: {
        jobs: params.get('queue') === 'webhooks' ? [
          { ...job, id: 'scheduled-retry', next_attempt_unix: Date.parse(nextRetry) / 1000 },
          { ...job, id: 'eligible-retry', next_attempt_unix: observationSecond },
          { ...job, id: 'delivered-webhook', state: 'delivered' },
        ] : [job],
        ...(readOnly ? { instance_read_only: true } : {}),
        sampled_at: sampledAt, has_more: hasNext, next_after: hasNext ? 'second-ci-page' : null,
        ...((params.get('queue') === 'mirrors' && schedulingPaused ||
           params.get('queue') === 'webhooks' && webhookPaused ||
           (params.get('queue') === 'ci' || params.get('queue') === 'revision_checks' || isSchedule) && dispatchPaused) ? { scheduling_paused: true } : {}),
      } });
    });
    await page.goto('/admin/background-jobs');
    await expect(page.getByText('first-page-job')).toBeVisible();
    const dispatchNotice = page.getByText('New runner assignments are paused by instance policy.', { exact: false });
    await expect(dispatchNotice).toBeVisible();
    await expect(page.getByRole('list', { name: 'CI pipelines' }).locator('dd').last()).toHaveText(/UTC$/);
    dispatchPaused = false;
    await page.getByRole('button', { name: 'Refresh jobs' }).click();
    await expect(dispatchNotice).toHaveCount(0);
    await expect(page.getByText('first-page-job')).toBeVisible();

    responseStatus = 503;
    await page.getByRole('button', { name: 'Refresh jobs' }).click();
    await expect(page.getByRole('alert')).toHaveText('Could not load the selected queue page.');
    await expect(page.getByText('first-page-job')).toBeVisible();
    const stale = page.getByText('Showing last successful snapshot, collected', { exact: false });
    await expect(stale).toBeVisible();
    await expect(stale.locator('time')).toHaveAttribute('datetime', '2026-12-12T03:00:00Z');
    await expect(page.getByRole('button', { name: 'Next page' })).toBeDisabled();
    responseStatus = 200;
    await page.getByRole('button', { name: 'Try again' }).click();
    await expect(stale).toHaveCount(0);
    await expect(page.getByText('first-page-job')).toBeVisible();
    await page.getByRole('button', { name: 'Next page' }).click();
    await expect(page.getByText('older-ci-job')).toBeVisible();
    await expect(page.getByRole('button', { name: 'Next page' })).toBeDisabled();
    expect(requests.at(-1)).toBe('queue=ci&after=second-ci-page');

    await page.getByRole('button', { name: 'Previous page' }).click();
    await expect(page.getByText('first-page-job')).toBeVisible();
    expect(requests.at(-1)).toBe('queue=ci');
    await page.getByRole('button', { name: 'Next page' }).click();
    await expect(page.getByText('older-ci-job')).toBeVisible();

    await page.getByRole('searchbox', { name: 'Find a job' }).fill('fixture');
    await page.getByRole('button', { name: 'Apply filters' }).click();
    await expect(page.getByText('first-page-job')).toBeVisible();
    expect(requests.at(-1)).toBe('queue=ci&q=fixture');
    await expect(page.getByRole('navigation', { name: 'Background jobs pages' })).toHaveCount(0);
    await page.getByLabel('Queue', { exact: true }).selectOption('mirrors');
    await expect.poll(() => requests.at(-1)).toBe('queue=mirrors');
    const stageFailure = 'local_publish_candidate_stage_failed';
    const mirrorStatus = page.getByRole('combobox', { name: 'Status' });
    await expect(mirrorStatus.getByRole('option', { name: 'In sync', exact: true })).toHaveAttribute('value', 'synced');
    await mirrorStatus.selectOption({
      label: 'Could not prepare and stage the snapshot in the temporary Lore checkout. No branch update was attempted.',
    });
    await expect(mirrorStatus).toHaveValue(stageFailure);
    await page.getByRole('button', { name: 'Apply filters' }).click();
    await expect.poll(() => requests.at(-1)).toBe(`queue=mirrors&state=${stageFailure}`);
    const diagnostic = page.getByRole('list', { name: 'Repository mirrors' }).getByText(
      'Could not prepare and stage the snapshot in the temporary Lore checkout. No branch update was attempted.',
    );
    await expect(diagnostic).toBeVisible();
    await expect(diagnostic).toHaveAttribute('title', stageFailure);
    schedulingPaused = true;
    const refreshJobs = page.getByRole('button', { name: 'Refresh jobs' });
    const policyNotice = page.getByText('New mirror runs are paused by instance policy.', { exact: false });
    await refreshJobs.click();
    await expect(policyNotice).toBeVisible();
    await expect(diagnostic).toBeVisible();
    const scheduled = page.getByRole('list', { name: 'Repository mirrors' }).locator('dd').last();
    await expect(scheduled).toHaveText('Paused');
    schedulingPaused = false;
    await refreshJobs.click();
    await expect(policyNotice).toHaveCount(0);
    await expect(scheduled).toHaveText(/UTC$/);

    readOnly = true;
    await refreshJobs.click();
    const readOnlyNotice = page.getByRole('status').filter({ hasText: 'Background jobs are paused in read-only mode.' });
    await expect(readOnlyNotice).toBeVisible();
    await expect(policyNotice).toHaveCount(0);
    await expect(scheduled).toHaveText('Paused');
    await expect(diagnostic).toBeVisible();
    await page.getByLabel('Queue', { exact: true }).selectOption('webhooks');
    await expect(readOnlyNotice).toBeVisible();
    const webhooks = page.getByRole('list', { name: 'Webhook deliveries' });
    const nextAttempts = webhooks.locator('dt').filter({ hasText: 'Next attempt' }).locator('xpath=following-sibling::dd');
    await expect(webhooks).toBeVisible();
    await expect(nextAttempts).toHaveText(['Paused', 'Paused']);
    await expect(webhooks.getByRole('listitem').filter({ hasText: 'delivered-webhook' }).getByText('Next attempt', { exact: true })).toHaveCount(0);
    await expect(dispatchNotice).toHaveCount(0);
    readOnly = false;
    webhookPaused = true;
    await refreshJobs.click();
    const webhookNotice = page.getByText('Outbound webhook delivery is paused by instance policy.', { exact: false });
    await expect(webhookNotice).toBeVisible();
    await expect(webhooks).toBeVisible();
    await expect(nextAttempts).toHaveText(['Paused', 'Paused']);
    await expect(dispatchNotice).toHaveCount(0);
    webhookPaused = false;
    await refreshJobs.click();
    await expect(webhookNotice).toHaveCount(0);
    await expect(nextAttempts.nth(0).locator('time')).toHaveAttribute('datetime', nextRetry);
    await expect(nextAttempts.nth(1)).toHaveText('Eligible for delivery');
    await page.getByLabel('Queue', { exact: true }).selectOption('mirrors');
    await expect(readOnlyNotice).toHaveCount(0);

    await mirrorStatus.selectOption({ label: 'Enter an exact status code' });
    await page.getByRole('textbox', { name: 'Exact status code' }).fill('older_status');
    await page.getByRole('button', { name: 'Apply filters' }).click();
    await expect.poll(() => requests.at(-1)).toBe('queue=mirrors&state=older_status');
    await page.getByRole('button', { name: 'Clear filters' }).click();
    await expect.poll(() => requests.at(-1)).toBe('queue=mirrors');
    await expect(mirrorStatus).toHaveValue('');

    await page.getByLabel('Queue', { exact: true }).selectOption('pipeline_schedules');
    const schedules = page.getByRole('list', { name: 'Pipeline schedules' });
    await expect(schedules.getByText('schedule-fixture')).toBeVisible();
    await expect(schedules.getByText('No attempt yet')).toBeVisible();
    await expect(schedules.getByText('Next scheduled time')).toBeVisible();
    const lastDecision = schedules.locator('div').filter({ has: page.getByText('Last scheduling decision', { exact: true }) });
    await expect(lastDecision.locator('dd')).toHaveText('Not recorded');
    await expect(schedules.locator('dd').last()).toHaveText(/UTC$/);
    const scheduleStatus = page.getByRole('combobox', { name: 'Last scheduling result' });
    for (const [state, label] of [
      ['parallel_plan_incompatible', 'This revision does not contain a compatible version 2 pipeline for parallel jobs.'],
      ['cache_required', 'Version 3 requires parallel jobs and job caches. Enable both in the schedule.'],
      ['cache_plan_incompatible', 'Job caches require a version 3 pipeline with a cache key.'],
      ['cache_variables', 'Job caches cannot run with managed CI/CD variables.'],
      ['runner_unavailable', 'Scheduled parallel jobs require the shared Docker runner service.'],
      ['approval_required', 'This revision requires deployment approval. Queue it manually as a parallel pipeline.'],
    ] as const) {
      await expect(scheduleStatus.getByRole('option', { name: label, exact: true })).toHaveAttribute('value', state);
      await scheduleStatus.selectOption({ label });
      await page.getByRole('button', { name: 'Apply filters' }).click();
      await expect.poll(() => requests.at(-1)).toBe(`queue=pipeline_schedules&state=${state}`);
      await expect(schedules.getByText(label, { exact: true })).toBeVisible();
      await expect(lastDecision.locator('time')).toHaveAttribute('datetime', '2023-11-14T21:43:20.000Z');
    }
    await scheduleStatus.selectOption({ label: 'Enter an exact status code' });
    await page.getByRole('textbox', { name: 'Exact status code' }).fill('older_schedule_result');
    await page.getByRole('button', { name: 'Apply filters' }).click();
    await expect.poll(() => requests.at(-1)).toBe('queue=pipeline_schedules&state=older_schedule_result');
    await expect(schedules.getByText('older schedule result', { exact: true })).toBeVisible();
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(width);
    dispatchPaused = true;
    await refreshJobs.click();
    await expect(page.getByText('New scheduled pipelines are paused by instance policy.')).toBeVisible();
    await expect(schedules.locator('dd').last()).toHaveText('Paused');
    await expect(lastDecision.locator('time')).toHaveAttribute('datetime', '2023-11-14T21:43:20.000Z');
    dispatchPaused = false;
    await refreshJobs.click();
    await expect(schedules.locator('dd').last()).toHaveText(/UTC$/);
    await page.getByLabel('Queue', { exact: true }).selectOption('webhooks');
    await expect.poll(() => requests.at(-1)).toBe('queue=webhooks');
    const status = page.getByRole('combobox', { name: 'Status' });
    await expect(status.locator('option')).toHaveText(['All states', 'Queued', 'Sending', 'Delivered', 'Failed']);
    await status.selectOption('queued');
    await page.getByRole('button', { name: 'Apply filters' }).click();
    await expect.poll(() => requests.at(-1)).toBe('queue=webhooks&state=queued');
    await page.getByLabel('Queue', { exact: true }).selectOption('merges');
    await expect.poll(() => requests.at(-1)).toBe('queue=merges');
    await expect(status.locator('option')).toHaveText([
      'All states', 'Queued', 'Waiting for required checks', 'Preparing', 'Preparation expired', 'Publishing', 'Merged', 'Failed', 'Cancelled', 'Outcome unknown',
    ]);
    const mergeQueue = page.getByRole('list', { name: 'Merge queue' });
    for (const [state, label] of [
      ['waiting_checks', 'Waiting for required checks'],
      ['preparation_expired', 'Preparation expired'],
    ] as const) {
      await status.selectOption({ label });
      await page.getByRole('button', { name: 'Apply filters' }).click();
      await expect.poll(() => requests.at(-1)).toBe(`queue=merges&state=${state}`);
      await expect(mergeQueue.getByText(label, { exact: true })).toBeVisible();
    }
    await status.selectOption('indeterminate');
    await page.getByRole('button', { name: 'Apply filters' }).click();
    await expect.poll(() => requests.at(-1)).toBe('queue=merges&state=indeterminate');
    await expect(page.getByRole('list', { name: 'Merge queue' }).getByText('Outcome unknown', { exact: true })).toBeVisible();
    await page.getByLabel('Queue', { exact: true }).selectOption('ci');
    await expect.poll(() => requests.at(-1)).toBe('queue=ci');
    await expect(status).toHaveValue('');
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);

    await page.getByRole('button', { name: 'Next page' }).click();
    await expect(page.getByText('older-ci-job')).toBeVisible();
    responseStatus = 503;
    await refreshJobs.click();
    await expect(page.getByRole('alert')).toHaveText('Could not load the selected queue page.');
    await expect(page.getByText('Page 2', { exact: true })).toBeVisible();
    await expect(page.getByText('older-ci-job')).toBeVisible();
    await expect(stale).toBeVisible();
    expect(requests.at(-1)).toBe('queue=ci&after=second-ci-page');
    responseStatus = 200;
    await page.getByRole('button', { name: 'Try again' }).click();
    await expect(stale).toHaveCount(0);
    await expect(page.getByText('older-ci-job')).toBeVisible();
    expect(requests.at(-1)).toBe('queue=ci&after=second-ci-page');

    responseStatus = 503;
    await page.getByRole('button', { name: 'Previous page' }).click();
    await expect(page.getByRole('alert')).toHaveText('Could not load the selected queue page.');
    await expect(page.getByText('older-ci-job')).toHaveCount(0);
    await expect(stale).toHaveCount(0);
    expect(requests.at(-1)).toBe('queue=ci');
    responseStatus = 200;
    await page.getByRole('button', { name: 'Try again' }).click();
    await expect(page.getByText('first-page-job')).toBeVisible();
    responseStatus = width === 390 ? 401 : 403;
    await refreshJobs.click();
    await expect(page.getByRole('alert')).toHaveText('Access to background jobs was denied. Check your session or administrator access.');
    await expect(page.getByText('older-ci-job')).toHaveCount(0);
    await expect(page.getByText('first-page-job')).toHaveCount(0);
    await expect(stale).toHaveCount(0);
    await expect(page.getByRole('navigation', { name: 'Background jobs pages' })).toHaveCount(0);
    await expect(page.getByRole('button', { name: 'Try again' })).toHaveCount(0);
    await expect(page.getByLabel('Queue', { exact: true })).toHaveCount(0);
  });
}

for (const width of [1440, 390]) {
  test(`production surface: a repository pause never presents a pipeline schedule as due at ${width}px`, async ({ page }) => {
    test.skip(test.info().project.name === 'api', 'Browser fixture test');
    await page.setViewportSize({ width, height: 850 });
    await page.emulateMedia({ colorScheme: width === 390 ? 'dark' : 'light' });
    await page.route('**/api/v1/auth/me', (route) => route.fulfill({ json: {
      user: { id: '00000000-0000-4000-8000-000000000001', username: 'operator', email: 'operator@example.test', is_admin: true },
    } }));
    const sampled = '2026-12-17T16:00:00Z';
    const decisionAt = '2026-12-17T15:00:00.000Z';
    const savedDue = Date.parse('2026-12-17T15:30:00Z') / 1000;
    const row = (name: string) => ({
      id: name, repository_id: name, repository: name, runner_id: '', state: 'branch_unavailable',
      time_unix: savedDue, last_decision_unix: Date.parse(decisionAt) / 1000,
    });
    let status = 200;
    let instancePaused = false;
    const cursor = 'next-saved-schedule-page';
    const requests: string[] = [];
    await page.route('**/api/v1/admin/background-jobs?*', (route) => {
      const query = new URL(route.request().url()).searchParams;
      const schedule = query.get('queue') === 'pipeline_schedules';
      const pageTwo = query.get('after') === cursor;
      requests.push(query.toString());
      if (status !== 200) return route.fulfill({ status, json: { error: 'request rejected' } });
      return route.fulfill({ json: {
        jobs: !schedule ? [] : pageTwo ? [row('legacy-response')] : [
          { ...row('paused-repository'), schedule_paused: true },
          { ...row('active-repository'), schedule_paused: false },
        ],
        ...(instancePaused ? { scheduling_paused: true } : {}),
        sampled_at: sampled, has_more: schedule && !pageTwo, next_after: schedule && !pageTwo ? cursor : null,
      } });
    });
    await page.goto('/admin/background-jobs');
    await page.getByLabel('Queue', { exact: true }).selectOption('pipeline_schedules');
    const schedules = page.getByRole('list', { name: 'Pipeline schedules', exact: true });
    const repository = (name: string) => schedules.getByRole('listitem').filter({ has: page.getByText(name, { exact: true }) });
    const paused = repository('paused-repository');
    const active = repository('active-repository');
    const lastDecision = paused.locator('div').filter({ has: page.getByText('Last scheduling decision', { exact: true }) });
    await expect(paused.locator('dd').last()).toHaveText('Paused for this repository');
    await expect(active.locator('dd').last()).toHaveText(/UTC$/);
    await expect(paused.locator('[data-state="branch_unavailable"]')).toBeVisible();
    await expect(lastDecision.locator('time')).toHaveAttribute('datetime', decisionAt);
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(width);

    const refresh = page.getByRole('button', { name: 'Refresh jobs' });
    instancePaused = true;
    await refresh.click();
    const instanceNotice = page.getByText('New scheduled pipelines are paused by instance policy.');
    await expect(instanceNotice).toBeVisible();
    await expect(paused.locator('dd').last()).toHaveText('Paused for this repository');
    await expect(active.locator('dd').last()).toHaveText('Paused');

    status = 503;
    await refresh.click();
    await expect(page.getByRole('alert')).toHaveText('Could not load the selected queue page.');
    await expect(page.getByText('Showing last successful snapshot, collected', { exact: false }).locator('time')).toHaveAttribute('datetime', sampled);
    await expect(paused.locator('dd').last()).toHaveText('Paused for this repository');
    await expect(lastDecision.locator('time')).toHaveAttribute('datetime', decisionAt);
    await expect(instanceNotice).toHaveCount(0);

    status = 200;
    instancePaused = false;
    await refresh.click();
    const next = page.getByRole('button', { name: 'Next page' });
    await next.click();
    await expect.poll(() => requests.at(-1)).toBe(`queue=pipeline_schedules&after=${cursor}`);
    await expect(repository('legacy-response').locator('dd').last()).toHaveText(/UTC$/);
    await expect(schedules.getByText('Paused for this repository')).toHaveCount(0);

    status = 403;
    await refresh.click();
    await expect(page.getByRole('alert')).toHaveText('Access to background jobs was denied. Check your session or administrator access.');
    await expect(schedules).toHaveCount(0);
  });
}

for (const width of [1440, 390]) {
  test(`guarded fixture: show why a mirror cannot schedule its next run at ${width}px`, async ({ page }) => {
    test.skip(test.info().project.name === 'api', 'Browser fixture test');
    await page.setViewportSize({ width, height: 850 });
    await page.emulateMedia({ colorScheme: width === 390 ? 'dark' : 'light' });
    await page.route('**/api/v1/auth/me', (route) => route.fulfill({ json: {
      user: { id: '00000000-0000-4000-8000-000000000001', username: 'operator', email: 'operator@example.test', is_admin: true },
    } }));
    const sampled = '2026-12-17T16:00:00Z';
    const savedDue = Date.parse('2026-12-17T15:30:00Z') / 1000;
    const row = (id: string, state: string, scope?: 'team' | 'repository') => ({
      id, repository_id: id, repository: `${id}-repo`, runner_id: '', state, time_unix: savedDue,
      ...(scope ? { mirror_pause_scope: scope } : {}),
    });
    let teamPaused = true;
    let instancePaused = false;
    let failure = false;
    await page.route('**/api/v1/admin/background-jobs?*', (route) => {
      const query = new URL(route.request().url()).searchParams;
      if (failure) return route.fulfill({ status: 503, json: { error: 'request rejected' } });
      return route.fulfill({ json: {
        jobs: query.get('queue') === 'mirrors' ? [
          row('team-paused', 'git_tls_failed', teamPaused ? 'team' : undefined),
          row('repo-paused', 'synced', 'repository'),
          row('leased-mirror', 'running', 'team'),
          row('disabled-mirror', 'disabled'),
          row('unrestricted-mirror', 'synced'),
        ] : [],
        ...(instancePaused ? { scheduling_paused: true } : {}),
        sampled_at: sampled, has_more: false, next_after: null,
      } });
    });
    await page.goto('/admin/background-jobs');
    await page.getByLabel('Queue', { exact: true }).selectOption('mirrors');
    const mirrors = page.getByRole('list', { name: 'Repository mirrors', exact: true });
    const mirror = (id: string) => mirrors.getByRole('listitem').filter({ has: page.getByText(id, { exact: true }) });
    const schedule = (id: string) => mirror(id).locator('dd').last();
    await expect(schedule('team-paused')).toHaveText('Paused by the owning Team');
    await expect(schedule('repo-paused')).toHaveText('Paused for this repository');
    await expect(schedule('leased-mirror')).toHaveText('Paused by the owning Team');
    await expect(mirror('leased-mirror').locator('[data-state="running"]')).toBeVisible();
    await expect(mirror('team-paused').locator('[data-state="git_tls_failed"]')).toBeVisible();
    await expect(schedule('disabled-mirror')).toHaveText('Not scheduled');
    await expect(schedule('unrestricted-mirror')).toHaveText(/UTC$/);
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(width);

    const refresh = page.getByRole('button', { name: 'Refresh jobs' });
    failure = true;
    await refresh.click();
    await expect(page.getByText('Showing last successful snapshot, collected', { exact: false }).locator('time')).toHaveAttribute('datetime', sampled);
    await expect(schedule('team-paused')).toHaveText('Paused by the owning Team');
    failure = false;
    instancePaused = true;
    await page.getByRole('button', { name: 'Try again' }).click();
    await expect(page.getByText('New mirror runs are paused by instance policy.', { exact: false })).toBeVisible();
    await expect(schedule('team-paused')).toHaveText('Paused');
    await expect(schedule('repo-paused')).toHaveText('Paused');
    await expect(schedule('disabled-mirror')).toHaveText('Not scheduled');

    instancePaused = false;
    teamPaused = false;
    await refresh.click();
    await expect(schedule('team-paused')).toHaveText(/UTC$/);
    await expect(schedule('repo-paused')).toHaveText('Paused for this repository');
    await expect(mirror('team-paused').locator('[data-state="git_tls_failed"]')).toBeVisible();
  });
}

test('production surface: watched issue email distinguishes a stale sample from current delivery policy', async ({ page }) => {
  test.skip(test.info().project.name === 'api', 'Browser fixture test');
  await page.route('**/api/v1/auth/me', (route) => route.fulfill({ json: {
    user: { id: '00000000-0000-4000-8000-000000000001', username: 'operator', email: 'operator@example.test', is_admin: true },
  } }));
  const initial = '2026-12-19T10:00:00Z';
  const updated = '2026-12-19T10:05:00Z';
  const disabled = 'Email notifications are disabled by the deployment operator.';
  const unconfigured = 'An operator must configure the SMTP relay.';
  let status = 200;
  let recovered = false;
  await page.route('**/api/v1/admin/background-jobs?*', (route) => {
    if (status !== 200) return route.fulfill({ status, json: { error: 'request rejected' } });
    const email = new URL(route.request().url()).searchParams.get('queue') === 'issue_email';
    return route.fulfill({ json: {
      jobs: [], has_more: false, sampled_at: recovered ? updated : initial,
      ...(email ? { email_summary: {
        counts: { queued: recovered ? 3 : 2 }, oldest_pending_unix: 0, paused_reason: recovered ? unconfigured : disabled,
      } } : {}),
    } });
  });

  await page.goto('/admin/background-jobs');
  await page.getByLabel('Queue', { exact: true }).selectOption('issue_email');
  const queued = page.getByLabel('Watched issue email status').getByText('Queued', { exact: true }).locator('..').locator('dd');
  await expect(queued).toHaveText('2');
  await expect(page.getByText(disabled, { exact: true })).toBeVisible();

  status = 503;
  await page.getByRole('button', { name: 'Refresh jobs' }).click();
  await expect(page.getByRole('alert')).toHaveText('Could not load the selected queue page.');
  const stale = page.getByText('Showing last successful snapshot, collected', { exact: false });
  await expect(stale.locator('time')).toHaveAttribute('datetime', initial);
  await expect(queued).toHaveText('2');
  await expect(page.getByText(disabled, { exact: true })).toHaveCount(0);

  recovered = true;
  status = 200;
  await page.getByRole('button', { name: 'Try again' }).click();
  await expect(queued).toHaveText('3');
  await expect(stale).toHaveCount(0);
  await expect(page.locator('time')).toHaveAttribute('datetime', updated);
  await expect(page.getByText(unconfigured, { exact: true })).toBeVisible();
  await expect(page.getByText(disabled, { exact: true })).toHaveCount(0);
});
