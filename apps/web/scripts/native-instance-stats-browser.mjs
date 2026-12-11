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
    await expect(page.getByRole('link', { name: 'Manage teams' })).toBeVisible();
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
    console.log(`Authenticated instance data verified on ${width}px ${colorScheme}`);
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
  await member.close();
} finally {
  await browser.close();
}
