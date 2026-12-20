import assert from 'node:assert/strict';
import { chromium, expect as baseExpect } from '@playwright/test';

const [origin] = process.argv.slice(2);
const expect = baseExpect.configure({ timeout: 12_000 });
const browser = await chromium.launch({
  args: ['--no-sandbox'],
  ...(process.env.SOURCELAB_TEST_CHROMIUM
    ? { executablePath: process.env.SOURCELAB_TEST_CHROMIUM }
    : {}),
});
const password = 'disposable-stats-fixture-password';
const credential = (username) => ({ email: `${username}@fixture.test`, password });
const loginFor = (page, username) =>
  page.request.post(`${origin}/api/v1/auth/login`, {
    headers: { Origin: origin },
    data: credential(username),
  });

try {
  for (const [width, colorScheme] of [[1440, 'light'], [390, 'dark']]) {
    const page = await browser.newPage({ viewport: { width, height: 850 }, colorScheme });
    const login = await loginFor(page, 'stats-admin');
    assert.equal(login.status(), 200, await login.text());
    await page.goto(`${origin}/admin`);
    await expect(page.getByRole('heading', { name: 'Instance overview', exact: true })).toBeVisible();
    await expect(page.getByText('Active admins: 1 · Suspended: 0')).toBeVisible();
    await expect(page.getByRole('link', { name: 'Manage repositories' })).toBeVisible();
    const overview = page.getByRole('region', { name: 'Instance overview' });
    await expect(overview.locator('a[href="/admin/stats"]')).toHaveCount(1);
    await expect(overview.getByRole('link', { name: 'View stats and usage' })).toBeVisible();
    assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true);
    const nav = page.getByRole('navigation', { name: 'Instance management' });
    if (width < 760) await nav.getByRole('button', { name: /Admin navigation/ }).click();
    await nav.getByRole('button', { name: 'Monitoring' }).click();
    await nav.getByRole('link', { name: 'Stats and usage', exact: true }).click();
    await expect(page.getByRole('heading', { name: 'Stats and usage', exact: true })).toBeVisible();
    await expect(page.getByRole('heading', { name: 'Server resources' })).toBeVisible();
    await expect(page.getByRole('heading', { name: 'Storage usage' })).toBeVisible();
    const refresh = page.getByRole('button', { name: 'Refresh statistics' });
    const sample = await page.request.get(`${origin}/api/v1/admin/stats`);
    assert.equal(sample.status(), 200, await sample.text());
    assert.equal(sample.headers()['cache-control'], 'private, no-store');
    const stats = await sample.json();
    assert.equal(stats.users, 2);
    assert.equal(stats.active_admins, 1);
    assert.equal(stats.database.backend, 'sqlite');
    assert.ok(stats.resource_usage.memory_bytes > 0);
    assert.ok(stats.resource_usage.storage.capacity_bytes > 0);
    assert.ok(!JSON.stringify(stats).includes('stats-member@fixture.test'));
    assert.equal(stats.repository_usage.measured_count, 11);
    assert.equal(stats.repository_usage.eligible_count, 13);
    assert.equal(stats.repository_usage.stale_count, 1);
    const ranking = page.getByRole('table', { name: 'Top 10 repositories by tracked file size' });
    const rows = ranking.locator('tbody > tr');
    await expect(rows).toHaveCount(10);
    await expect(rows.nth(0)).toContainText('stats-member/ranked-10');
    await expect(rows.nth(0)).toContainText('10 KiB');
    await expect(rows.nth(0)).toContainText('Archived');
    await expect(rows.nth(9)).toContainText('stats-member/ranked-01');
    await expect(page.getByText('11 of 13 eligible repositories measured in the last 24 hours.', { exact: false })).toBeVisible();
    await expect(ranking.getByText('ranked-11', { exact: false })).toHaveCount(0);
    await expect
      .poll(async () => {
        const response = await page.request.get(`${origin}/api/v1/admin/stats`);
        return (await response.json()).resource_usage.cpu_percent;
      }, { timeout: 10_000, intervals: [1000] }).not.toBeNull();
    const next = page.waitForResponse((response) => response.url() === `${origin}/api/v1/admin/stats`);
    await refresh.click();
    assert.equal((await next).status(), 200);
    await expect(page.getByText('CPU usage', { exact: true }).locator('..').locator('dd')).toContainText('%');
    await expect(page.getByText('HTTP response rate', { exact: true }).locator('..').locator('dd')).toContainText('/s');
    await expect(page.getByText(/Filesystem/i)).toBeVisible();
    assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true);
    await page.getByRole('link', { name: 'Server settings', exact: true }).filter({ visible: true }).click();
    await expect(page.getByRole('heading', { name: 'Server settings', exact: true })).toBeVisible();
    if (width < 760) await nav.getByRole('button', { name: /Admin navigation/ }).click();
    const ciNavigation = nav.getByRole('button', { name: 'CI/CD' });
    if (await ciNavigation.getAttribute('aria-expanded') !== 'true') await ciNavigation.click();
    await nav.getByRole('link', { name: 'Instance runners', exact: true }).click();
    await expect(page.getByRole('heading', { name: 'Instance runners', exact: true })).toBeVisible();
    if (width < 760) await nav.getByRole('button', { name: /Admin navigation/ }).click();
    await nav.getByRole('link', { name: 'Jobs', exact: true }).click();
    await expect(page.getByRole('heading', { name: 'Background jobs', exact: true })).toBeVisible();
    await expect(page.getByText('fixture-pipeline', { exact: true })).toBeVisible();
    await expect(page.getByRole('list', { name: 'CI pipelines' }).getByText('Queued', { exact: true })).toBeVisible();
    await expect(page.getByText('ranked-10', { exact: true })).toBeVisible();
    await page.getByRole('searchbox', { name: 'Find a job' }).fill('ranked-10');
    await page.getByLabel('Status', { exact: true }).selectOption('success');
    await page.getByRole('button', { name: 'Apply filters' }).click();
    await expect(page.getByText('No jobs match these filters.')).toBeVisible();
    await page.getByLabel('Status', { exact: true }).selectOption('queued');
    await page.getByRole('button', { name: 'Apply filters' }).click();
    await expect(page.getByText('fixture-pipeline', { exact: true })).toBeVisible();
    const jobs = await page.request.get(`${origin}/api/v1/admin/background-jobs?queue=ci`);
    assert.equal(jobs.status(), 200);
    assert.ok(!(await jobs.text()).includes('private-fixture-lease'));
    await page.getByLabel('Queue', { exact: true }).selectOption('merges');
    await expect(page.getByText('fixture-merge', { exact: true })).toBeVisible();
    await expect(page.getByRole('list', { name: 'Merge queue' }).getByText('Publishing', { exact: true })).toBeVisible();
    await page.getByLabel('Queue', { exact: true }).selectOption('mirrors');
    await expect(page.getByText('fixture-mirror', { exact: true })).toBeVisible();
    const mirrorStatus = page.getByLabel('Status', { exact: true });
    const apply = page.getByRole('button', { name: 'Apply filters' });
    await mirrorStatus.selectOption({ label: 'In sync' });
    await apply.click();
    await expect(page.getByText('No jobs match these filters.')).toBeVisible();
    await mirrorStatus.selectOption({
      label: 'The files were prepared, but native Lore could not stage them. No branch update was attempted.',
    });
    await apply.click();
    await expect(page.getByText('fixture-mirror', { exact: true })).toBeVisible();
    const refreshed = page.waitForResponse((r) => r.url().includes('/admin/background-jobs?queue=mirrors'));
    await page.getByRole('button', { name: 'Refresh jobs' }).click();
    assert.equal((await refreshed).status(), 200);
    assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true);
    console.log(`Authenticated instance stats and background queues verified on ${width}px ${colorScheme}`);
    await page.close();
  }

  const member = await browser.newPage();
  const login = await loginFor(member, 'stats-member');
  assert.equal(login.status(), 200, await login.text());
  await member.goto(`${origin}/admin`);
  await expect(member.getByRole('alert')).toContainText('Only an instance administrator');
  await expect(member.getByRole('navigation', { name: 'Instance management' })).toHaveCount(0);
  await member.goto(`${origin}/admin/settings`);
  await expect(member.getByRole('alert')).toContainText('Only an instance administrator');
  await expect(member.getByRole('link', { name: 'Stats and usage' })).toHaveCount(0);
  await member.goto(`${origin}/admin/stats`);
  await expect(member.getByRole('alert')).toContainText('Only an instance administrator');
  await expect(member.getByRole('heading', { name: 'Server resources' })).toHaveCount(0);
  await expect(member.getByRole('table', { name: 'Top 10 repositories by tracked file size' })).toHaveCount(0);
  const denied = await member.request.get(`${origin}/api/v1/admin/stats`);
  assert.equal(denied.status(), 403, await denied.text());
  assert.equal(denied.headers()['cache-control'], 'private, no-store');
  await member.goto(`${origin}/admin/background-jobs`);
  await expect(member.getByRole('alert')).toContainText('Only an instance administrator');
  const deniedJobs = await member.request.get(`${origin}/api/v1/admin/background-jobs?queue=ci`);
  assert.equal(deniedJobs.status(), 403);
  await member.close();
} finally {
  await browser.close();
}
