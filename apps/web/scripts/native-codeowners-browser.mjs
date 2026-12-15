import assert from 'node:assert/strict';
import { chromium, expect } from '@playwright/test';

const [origin, pullID] = process.argv.slice(2);
const browser = await chromium.launch({ args: ['--no-sandbox'] });
try {
  for (const [width, colorScheme] of [[1440, 'light'], [390, 'dark']]) {
    const page = await browser.newPage({ viewport: { width, height: 850 }, colorScheme });
    try {
      await page.goto(`${origin}/owner/native-merge/pulls/${pullID}`);
      const people = page.getByRole('region', { name: 'People', exact: true });
      const control = people.getByRole('button', { name: 'Find code owners' });
      const requested = people.getByRole('button', { name: 'Remove outsider as reviewer' });
      await expect(control).toBeVisible();
      const response = page.waitForResponse((res) => new URL(res.url()).pathname.endsWith('/people/code-owner-suggestions'));
      await control.click();
      assert.equal((await response).status(), 200);
      await expect(people.getByText('Code owners from the reviewed target revision.', { exact: false })).toBeVisible();
      await expect(people.getByLabel('Person', { exact: true }).locator('option')).toHaveText(['outsider']);
      await expect(requested).toHaveCount(0);
      const assignment = page.waitForRequest((req) => req.method() === 'PUT' && new URL(req.url()).pathname.includes('/people/reviewer/'));
      await people.getByRole('button', { name: 'Save', exact: true }).click();
      const pin = new URL((await assignment).url()).searchParams;
      const reviewed = new URL((await response).url()).searchParams;
      assert.equal(pin.get('base_revision'), reviewed.get('base_revision'));
      assert.equal(pin.get('head_revision'), reviewed.get('head_revision'));
      await expect(requested).toBeVisible();
      assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true);
      await requested.click();
      await expect(requested).toHaveCount(0);
      console.log(`Code Owners explicit review request: ${width}px ${colorScheme} passed`);
    } finally {
      await page.close();
    }
  }
} finally {
  await browser.close();
}
