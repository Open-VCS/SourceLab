import { expect, type Page, test } from './fixture';

const resource = (sample: number, sampled_at: string) => ({
  sampled_at, scope: 'sourcelab_process',
  cpu_percent: sample, memory_bytes: 1024, memory_limit_bytes: null,
  http_response_bytes_per_second: null, storage: null,
});

async function mockAdmin(page: Page) {
  await page.route('**/api/v1/auth/me', (route) => route.fulfill({ json: {
    user: { id: '00000000-0000-4000-8000-000000000001', username: 'operator', email: 'operator@example.test', is_admin: true },
  } }));
  await page.route('**/api/v1/instance', (route) => route.fulfill({ json: {
    name: 'SourceLab', allow_public_registration: true, default_repository_visibility: 'private',
  } }));
  await page.route('**/api/v1/instance/announcements', (route) => route.fulfill({ json: { announcements: [] } }));
}

const statistics = (sameTime: string) => ({
  sampled_at: sameTime, version: 'test', database: { backend: 'sqlite' },
  lore: { status: 'not_configured', version: '' }, resource_usage: resource(10, sameTime),
  repository_usage: { eligible_count: 0, measured_count: 0, stale_count: 0, top_repositories: [] },
  users: 5, admins: 2, active_admins: 1, suspended_users: 1, teams: 1, access_groups: 4,
  repositories: 10, public_repositories: 3, private_repositories: 7, archived_repositories: 2,
  issues: 25, open_issues: 5, pull_requests: 9, open_pull_requests: 2, active_package_versions: 2, package_payload_bytes: 150,
});

for (const outage of ['failed request', 'unchanged sample']) {
  test(`resource polling stays lightweight, reports delays and recovers after: ${outage}`, async ({ page }) => {
    const sameTime = '2026-12-11T17:04:00Z';
    const nextTime = '2026-12-11T17:04:05Z';
    let fullReads = 0;
    let resourceReads = 0;
    let releaseFirst = () => {};
    let recovered = false;

    await page.clock.install();
    await mockAdmin(page);
    await page.route('**/api/v1/admin/stats', (route) => {
      fullReads += 1;
      return route.fulfill({ json: statistics(sameTime) });
    });
    await page.route('**/api/v1/admin/stats/resources', async (route) => {
      resourceReads += 1;
      if (resourceReads === 1) await new Promise<void>((resolve) => { releaseFirst = resolve; });
      if (recovered) {
        await route.fulfill({ json: { resource_usage: resource(30, nextTime) } });
      } else if (outage === 'failed request') {
        await route.fulfill({ status: 503 });
      } else {
        await route.fulfill({ json: { resource_usage: resource(10, sameTime) } });
      }
    });

    await page.goto('/admin/stats');
    const resources = page.getByRole('region', { name: 'Server resources' });
    const cpu = resources.getByText('CPU usage', { exact: true }).locator('..').locator('dd');
    await expect(cpu).toContainText('10%');
    await expect(resources.getByText('1 KiB', { exact: true })).toBeVisible();
    await expect(page.getByText('Teams', { exact: true }).filter({ visible: true }).locator('..')).toContainText('1');
    expect(fullReads).toBe(1);
    const delay = resources.getByText('Resource readings are delayed.');
    await expect(delay).toHaveCount(0);

    await page.clock.runFor(5000);
    await expect.poll(() => resourceReads).toBe(1);
    await page.clock.runFor(5000);
    expect(resourceReads).toBe(1);
    await expect(delay).toHaveCount(0);
    const stale = page.waitForResponse((response) => response.url().endsWith('/stats/resources'));
    releaseFirst();
    await stale;
    // Allow the first poll tick after the 15-second sample age threshold.
    await page.clock.runFor(10000);
    await expect(delay).toBeVisible();
    await expect(cpu).toContainText('10%');

    await page.evaluate(() => {
      Object.defineProperty(document, 'visibilityState', { configurable: true, value: 'hidden' });
      document.dispatchEvent(new Event('visibilitychange'));
    });
    const readsBeforeHide = resourceReads;
    await page.clock.runFor(10000);
    expect(resourceReads).toBe(readsBeforeHide);
    await expect(delay).toBeVisible();
    recovered = true;
    await page.evaluate(() => {
      Object.defineProperty(document, 'visibilityState', { configurable: true, value: 'visible' });
      document.dispatchEvent(new Event('visibilitychange'));
    });
    await expect(cpu).toContainText('30%');
    await expect(delay).toHaveCount(0);
    expect(fullReads).toBe(1);
    expect(resourceReads).toBe(readsBeforeHide + 1);

    await page.getByRole('button', { name: 'Refresh statistics' }).click();
    await expect.poll(() => fullReads).toBe(2);
    await expect(page.getByRole('button', { name: 'Refresh statistics' })).toBeEnabled();
    await expect(cpu).toContainText('30%');
  });
}

test('resource polling distinguishes a missing sample, a failed read and measured zeros', async ({ page }) => {
  const start = '2026-12-11T17:04:00Z';
  const measured = '2026-12-11T17:04:10Z';
  let polls = 0;
  await page.clock.install();
  await mockAdmin(page);
  await page.route('**/api/v1/admin/stats', (route) => route.fulfill({ json: { ...statistics(start), resource_usage: null } }));
  await page.route('**/api/v1/admin/stats/resources', (route) => {
    polls++;
    if (polls === 1 || polls === 4) return route.fulfill({ status: 503 });
    if (polls === 2) return route.fulfill({ json: { resource_usage: {
      ...resource(0, measured), memory_bytes: null, http_response_bytes_per_second: 0,
    } } });
    if (polls === 3) return route.fulfill({ json: { resource_usage: null } });
    return route.fulfill({ json: { resource_usage: resource(20, '2026-12-11T17:04:25Z') } });
  });

  await page.goto('/admin/stats');
  const resources = page.getByRole('region', { name: 'Server resources' });
  const status = resources.getByRole('status');
  const metric = (name: string) => resources.getByText(name, { exact: true }).locator('..').locator('dd');
  await expect(status).toContainText('No current resource sample');
  await expect(metric('CPU usage')).toHaveText('Not available');
  await page.clock.runFor(5000);
  await expect(status).toContainText('Could not refresh server resources');
  await expect(status).not.toContainText('last available sample');
  await expect(resources.locator('time')).toHaveCount(0);
  await page.clock.runFor(5000);
  await expect(metric('CPU usage')).toHaveText('0%');
  await expect(metric('Memory in use')).toHaveText('Not available');
  await expect(metric('HTTP response rate')).toHaveText('0 B/s');
  await expect(status).toBeEmpty();
  for (const message of ['No current resource sample', 'Could not refresh server resources']) {
    await page.clock.runFor(5000);
    await expect(status).toContainText(message);
    await expect(status).toContainText('Showing the last available sample');
    await expect(resources.locator('time')).toHaveAttribute('datetime', measured);
    await expect(metric('CPU usage')).toHaveText('0%');
  }
  await page.clock.runFor(5000);
  await expect(metric('CPU usage')).toHaveText('20%');
  await expect(status).toBeEmpty();
});

test('recovers initial statistics through bounded foreground retries', async ({ page }) => {
  const now = '2026-12-11T17:04:00Z';
  let fullReads = 0;
  let resourceReads = 0;

  await page.clock.install();
  await mockAdmin(page);
  await page.route('**/api/v1/admin/stats', (route) => {
    fullReads += 1;
    return fullReads < 3
      ? route.fulfill({ status: 503 })
      : route.fulfill({ json: statistics(now) });
  });
  await page.route('**/api/v1/admin/stats/resources', (route) => {
    resourceReads += 1;
    return route.fulfill({ json: { resource_usage: resource(20, '2026-12-11T17:04:05Z') } });
  });

  await page.goto('/admin/stats');
  await expect(page.getByRole('alert')).toContainText('Could not load instance statistics');
  expect(fullReads).toBe(1);
  await page.clock.runFor(10000);
  await expect.poll(() => fullReads).toBe(2);
  await expect(page.getByRole('button', { name: 'Try again' })).toBeEnabled();

  await page.evaluate(() => {
    Object.defineProperty(document, 'visibilityState', { configurable: true, value: 'hidden' });
    document.dispatchEvent(new Event('visibilitychange'));
  });
  await page.clock.runFor(30000);
  expect(fullReads).toBe(2);
  expect(resourceReads).toBe(0);
  await page.evaluate(() => {
    Object.defineProperty(document, 'visibilityState', { configurable: true, value: 'visible' });
    document.dispatchEvent(new Event('visibilitychange'));
  });

  const resources = page.getByRole('region', { name: 'Server resources' });
  const cpu = resources.getByText('CPU usage', { exact: true }).locator('..').locator('dd');
  await expect(cpu).toContainText('10%');
  expect(fullReads).toBe(3);
  await page.clock.runFor(5000);
  await expect(cpu).toContainText('20%');
  expect(fullReads).toBe(3);
  expect(resourceReads).toBe(1);
});

test('does not automatically retry a denied statistics request', async ({ page }) => {
  let fullReads = 0;
  await page.clock.install();
  await mockAdmin(page);
  await page.route('**/api/v1/admin/stats', (route) => {
    fullReads += 1;
    return route.fulfill({ status: 403 });
  });
  await page.goto('/admin/stats');
  await expect(page.getByRole('alert')).toContainText('Access to instance statistics was denied.');
  await page.clock.runFor(90000);
  expect(fullReads).toBe(1);
  await expect(page.getByRole('button', { name: 'Try again' })).toBeEnabled();
});

for (const [source, status, width] of [['resource poll', 403, 1440], ['manual refresh', 401, 390]] as const) {
  test(`clears privileged statistics after denied ${source} at ${width}px`, async ({ page }) => {
    const now = '2026-12-11T17:04:00Z';
    const privateRepository = 'private-fixture-repository';
    let denied = false;
    let polls = 0;
    let reads = 0;
    await page.clock.install();
    await page.setViewportSize({ width, height: 850 });
    await mockAdmin(page);
    await page.route('**/api/v1/admin/stats', (route) => {
      reads += 1;
      if (denied && source === 'manual refresh') return route.fulfill({ status });
      return route.fulfill({ json: { ...statistics(now), repository_usage: {
        eligible_count: 1, measured_count: 1, stale_count: 0,
        top_repositories: [{ id: 'private-fixture', slug: privateRepository, logical_bytes: 3072, measured_at: now, archived: false }],
      } } });
    });
    await page.route('**/api/v1/admin/stats/resources', (route) => {
      polls += 1;
      return denied && source === 'resource poll'
        ? route.fulfill({ status })
        : route.fulfill({ json: { resource_usage: resource(20, '2026-12-11T17:04:05Z') } });
    });
    await page.goto('/admin/stats');
    await expect(page.getByText(privateRepository, { exact: true })).toBeVisible();
    const resources = page.getByRole('region', { name: 'Server resources' });
    await expect(resources).toBeVisible();
    denied = true;
    if (source === 'resource poll') await page.clock.runFor(5000);
    else await page.getByRole('button', { name: 'Refresh statistics' }).click();
    await expect(page.getByRole('alert')).toContainText('Access to instance statistics was denied.');
    await expect(page.getByText(privateRepository, { exact: true })).toHaveCount(0);
    await expect(resources).toHaveCount(0);
    const previous = [polls, reads];
    await page.clock.runFor(30000);
    expect([polls, reads]).toEqual(previous);
    denied = false;
    await page.getByRole('button', { name: 'Try again' }).click();
    await expect(page.getByText(privateRepository, { exact: true })).toBeVisible();
    await expect(resources).toBeVisible();
    await expect(page.getByRole('alert')).toHaveCount(0);
  });
}

test('a newer but already delayed sample does not disguise a stalled sampler', async ({ page }) => {
  const current = '2026-12-11T17:04:00Z';
  let reads = 0;
  await page.clock.install();
  await mockAdmin(page);
  await page.route('**/api/v1/admin/stats', (route) => route.fulfill({ json: statistics(current) }));
  await page.route('**/api/v1/admin/stats/resources', (route) => {
    reads += 1;
    return route.fulfill({ json: reads === 1 ? {
      resource_usage: resource(20, '2026-12-11T17:04:05Z'), observed_at: '2026-12-11T17:04:35Z',
    } : {
      resource_usage: resource(30, '2026-12-11T17:04:38Z'), observed_at: '2026-12-11T17:04:40Z',
    } });
  });
  await page.goto('/admin/stats');
  const resources = page.getByRole('region', { name: 'Server resources' });
  await expect(resources.getByText('10%', { exact: true })).toBeVisible();
  await page.clock.runFor(5000);
  await expect(resources.getByText('20%', { exact: true })).toBeVisible();
  await expect(resources.getByText('Resource readings are delayed.')).toBeVisible();
  await page.clock.runFor(5000);
  await expect(resources.getByText('30%', { exact: true })).toBeVisible();
  await expect(resources.getByText('Resource readings are delayed.')).toHaveCount(0);
});

test('statistics refresh keeps keyboard focus and ignores repeat activation while busy', async ({ page }) => {
  const collected = '2026-12-11T17:04:00Z';
  const refreshed = '2026-12-11T17:04:05Z';
  let reads = 0;
  const failRefresh = Promise.withResolvers<void>();
  const finishRetry = Promise.withResolvers<void>();
  const finishLaterRefresh = Promise.withResolvers<void>();

  await page.clock.install();
  await page.setViewportSize({ width: 320, height: 760 });
  await mockAdmin(page);
  await page.route('**/api/v1/admin/stats', async (route) => {
    switch (++reads) {
      case 2:
        await failRefresh.promise;
        return route.fulfill({ status: 503 });
      case 3:
        await finishRetry.promise;
        break;
      case 4:
        await finishLaterRefresh.promise;
        break;
    }
    return route.fulfill({ json: statistics(reads === 1 ? collected : refreshed) });
  });
  await page.goto('/admin/stats');
  const resources = page.getByRole('region', { name: 'Server resources' });
  const refresh = page.getByRole('button', { name: 'Refresh statistics' });
  const retry = page.getByRole('button', { name: 'Try again' });
  await expect(resources.getByText('10%', { exact: true })).toBeVisible();
  await refresh.focus();
  const initialScroll = await page.evaluate(() => window.scrollY);

  await page.keyboard.press('Enter');
  try {
    await expect(refresh).toBeDisabled();
    await expect(refresh).toBeFocused();
    await expect(page.getByText('Refreshing statistics…')).toBeVisible();
    await page.keyboard.press('Enter');
    await refresh.click({ force: true });
    expect(reads).toBe(2);
  } finally {
    failRefresh.resolve();
  }
  await expect(page.getByRole('alert')).toContainText('Showing the last successful results.');
  await expect(resources.locator('time')).toHaveAttribute('datetime', collected);
  await expect(retry).toBeEnabled();
  await expect(retry).toBeFocused();
  expect(await page.evaluate(() => window.scrollY)).toBe(initialScroll);

  await page.keyboard.press('Enter');
  try {
    await expect(refresh).toBeDisabled();
    await expect(refresh).toBeFocused();
  } finally {
    finishRetry.resolve();
  }
  await expect(refresh).toBeEnabled();
  await expect(resources.locator('time')).toHaveAttribute('datetime', refreshed);
  await expect(refresh).toBeFocused();

  await page.keyboard.press('Enter');
  const usageTrends = page.getByRole('link', { name: 'Usage trends', exact: true });
  try {
    await expect(refresh).toBeDisabled();
    await page.keyboard.press('Shift+Tab');
    await expect(usageTrends).toBeFocused();
  } finally {
    finishLaterRefresh.resolve();
  }
  await expect(refresh).toBeEnabled();
  await expect(usageTrends).toBeFocused();
  expect(reads).toBe(4);
});
