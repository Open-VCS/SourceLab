import assert from 'node:assert/strict';
import { chromium, expect as configuredExpect } from '@playwright/test';

const [origin, phase] = process.argv.slice(2);
const expect = configuredExpect.configure({ timeout: 12_000 });
const browser = await chromium.launch({
  args: ['--no-sandbox'],
  ...(process.env.SOURCELAB_TEST_CHROMIUM ? { executablePath: process.env.SOURCELAB_TEST_CHROMIUM } : {}),
});
const credential = (username) => ({
  username, email: `${username}@example.test`, password: 'disposable-usage-trends-password',
});
const auth = (page, action, username) => page.request.post(`${origin}/api/v1/auth/${action}`, {
  headers: { Origin: origin }, data: credential(username),
});
try {
  if (phase === 'empty') {
    const admin = await browser.newPage();
    for (const [page, username] of [[admin, 'trends-admin'], [await browser.newPage(), 'trends-member']]) {
      const registration = await auth(page, 'register', username);
      assert.equal(registration.status(), 201, await registration.text());
    }
    await admin.goto(`${origin}/admin/stats`);
    const emptyRead = admin.waitForResponse(`${origin}/api/v1/admin/usage-trends`);
    await admin.getByRole('link', { name: 'Usage trends', exact: true }).click();
    await expect(admin.getByRole('heading', { name: 'No daily samples yet' })).toBeVisible();
    const { observed_at: emptyCheckedAt } = await (await emptyRead).json();
    assert.ok(Number.isFinite(Date.parse(emptyCheckedAt)));
    await expect(admin.getByText(/Last checked:/).locator('time')).toHaveAttribute('datetime', emptyCheckedAt);
    await expect(admin.getByText(/Latest sample:/)).toHaveCount(0);
    await expect(admin.getByRole('region', { name: 'Users trend' })).toHaveCount(0);
  } else if (phase === 'history') {
    for (const [width, colorScheme] of [[1440, 'light'], [390, 'dark']]) {
      const page = await browser.newPage({ viewport: { width, height: 850 }, colorScheme });
      const login = await auth(page, 'login', 'trends-admin');
      assert.equal(login.status(), 200, await login.text());
      const response = page.waitForResponse(`${origin}/api/v1/admin/usage-trends`);
      await page.goto(`${origin}/admin/usage-trends`);
      await expect(page.getByRole('heading', { name: 'Usage trends', exact: true })).toBeVisible();
      await expect(page.getByText(/Showing 3 samples from the last 365 UTC dates/)).toBeVisible();
      const history = await (await response).json();
      const sampledAt = history.samples.at(-1).sampled_at;
      assert.ok(Date.parse(history.observed_at) >= Date.parse(sampledAt));
      const lastChecked = page.getByText(/Last checked:/).locator('time');
      const latestSample = page.getByText(/Latest sample:/).locator('time');
      await expect(lastChecked).toHaveAttribute('datetime', history.observed_at);
      await expect(latestSample).toHaveAttribute('datetime', sampledAt);
      const refreshRead = page.waitForResponse(`${origin}/api/v1/admin/usage-trends`);
      await page.getByRole('button', { name: 'Refresh trends' }).click();
      const refreshed = await (await refreshRead).json();
      assert.ok(Date.parse(refreshed.observed_at) > Date.parse(history.observed_at));
      await expect(lastChecked).toHaveAttribute('datetime', refreshed.observed_at);
      await expect(latestSample).toHaveAttribute('datetime', sampledAt);
      const accessGroups = page.getByRole('region', { name: 'Access groups trend' });
      await expect(accessGroups).toContainText('1 at latest sample');
      await expect(accessGroups.locator('polyline')).toHaveCount(1);
      await expect(accessGroups.locator('.sample-dot')).toHaveCount(1);
      await page.getByText('Exact daily counts', { exact: true }).click();
      const table = page.getByRole('table', { name: 'Recorded counts, newest first (UTC)' });
      const rows = table.locator('tbody > tr');
      await expect(rows).toHaveCount(3);
      assert.deepEqual(await rows.nth(0).getByRole('cell').allTextContents(), ['2', '0', '1']);
      assert.deepEqual(await rows.nth(2).getByRole('cell').allTextContents(), ['2', '0', '0']);
      assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true);
      await page.close();
    }
    const member = await browser.newPage();
    const login = await auth(member, 'login', 'trends-member');
    assert.equal(login.status(), 200, await login.text());
    await member.goto(`${origin}/admin/usage-trends`);
    await expect(member.getByRole('alert')).toContainText('Only an instance administrator');
    await expect(member.getByRole('region', { name: 'Users trend' })).toHaveCount(0);
    await expect(member.getByText(/Last checked:/)).toHaveCount(0);
    const response = await member.request.get(`${origin}/api/v1/admin/usage-trends`);
    assert.equal(response.status(), 403, await response.text());
    assert.equal(response.headers()['cache-control'], 'private, no-store');
  } else {
    throw new Error('Unexpected browser test phase');
  }
  console.log(`Usage trends ${phase} verified on actual SourceLab.`);
} finally {
  await browser.close();
}
