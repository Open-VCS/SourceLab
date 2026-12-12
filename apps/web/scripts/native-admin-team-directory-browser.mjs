import assert from 'node:assert/strict';
import { chromium, expect } from '@playwright/test';

const [origin] = process.argv.slice(2);
const browser = await chromium.launch({ args: ['--no-sandbox'] });

try {
  for (const [width, colorScheme] of [[1440, 'light'], [390, 'dark']]) {
    const page = await browser.newPage({ viewport: { width, height: 850 }, colorScheme });
    for (const [username, status] of [['stats-member', 403], ['stats-admin', 200]]) {
      const login = await page.request.post(`${origin}/api/v1/auth/login`, {
        headers: { Origin: origin },
        data: { email: `${username}@fixture.test`, password: 'disposable-stats-fixture-password' },
      });
      assert.equal(login.status(), 200, await login.text());
      await page.goto(`${origin}/admin/teams`);
      const response = await page.request.get(`${origin}/api/v1/admin/teams`);
      assert.equal(response.status(), status, await response.text());
      if (status === 403) {
        await expect(page.getByRole('alert')).toContainText('Only an instance administrator');
        continue;
      }
      const directory = page.getByRole('list', { name: 'Instance Teams' });
      await expect(directory.getByRole('heading', { name: 'Stats Org' })).toBeVisible();
      await expect(directory.getByText('13', { exact: true })).toBeVisible();
      assert.ok(!(await response.text()).includes('ranked-00'));
      await page.getByRole('searchbox', { name: 'Find a Team' }).fill('no-such-team');
      await page.getByRole('button', { name: 'Search', exact: true }).click();
      await expect(page.getByText('No Teams match your search.')).toBeVisible();
      assert.equal(await page.evaluate(() => document.documentElement.scrollWidth), width);
    }
    await page.close();
    console.log(`Authenticated Team directory verified at ${width}px ${colorScheme}`);
  }
} finally {
  await browser.close();
}
