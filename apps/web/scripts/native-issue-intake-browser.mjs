import assert from 'node:assert/strict';
import { chromium, expect } from '@playwright/test';

const [origin] = process.argv.slice(2);
const browser = await chromium.launch({
  args: ['--no-sandbox'],
  ...(process.env.SOURCELAB_TEST_CHROMIUM ? { executablePath: process.env.SOURCELAB_TEST_CHROMIUM } : {}),
});
try {
  for (const [width, colorScheme] of [[1440, 'light'], [390, 'dark']]) {
    const context = await browser.newContext({ baseURL: origin, viewport: { width, height: 850 }, colorScheme });
    try {
      const signIn = await context.request.post('/api/v1/auth/login', {
        headers: { Origin: origin },
        data: { email: 'mirrorowner@example.test', password: 'disposable-strong-password' },
      });
      assert.equal(signIn.status(), 200, await signIn.text());
      const page = await context.newPage();
      const issues = '/mirrorowner/intake/issues';
      const restriction = 'An instance administrator has paused new issues. Existing issues remain available.';
      await page.goto(issues);
      await expect(page.getByText(restriction, { exact: false })).toBeVisible();
      await expect(page.getByRole('link', { name: 'Existing issue updated', exact: true })).toBeVisible();
      await expect(page.getByRole('link', { name: 'New issue', exact: true })).toHaveCount(0);
      await page.goto(`${issues}/new`);
      await expect(page.getByRole('heading', { name: 'New issues are paused' })).toBeVisible();
      await expect(page.getByText(restriction)).toBeVisible();
      await expect(page.getByRole('region', { name: 'Issue composer' })).toHaveCount(0);
      assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true);
    } finally {
      await context.close();
    }
  }
} finally {
  await browser.close();
}
