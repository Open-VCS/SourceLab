import assert from 'node:assert/strict';
import { chromium, expect } from '@playwright/test';

const [origin, mode] = process.argv.slice(2);
const accounts = {
  legacy: ['issue-writer@example.test', 'disposable-strong-password'],
  reader: ['issue-intake-outsider@example.test', 'disposable-fixture-password'],
};
const [email, password] = accounts[mode] ?? ['mirrorowner@example.test', 'disposable-strong-password'];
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
        data: { email, password },
      });
      assert.equal(signIn.status(), 200, await signIn.text());
      const page = await context.newPage();
      if (mode === 'reader') {
        await page.goto('/mirrorowner/legacy-issues/issues');
        await expect(page.getByRole('link', { name: 'Existing issue', exact: true })).toBeVisible();
        await expect(page.getByRole('link', { name: 'New issue', exact: true })).toHaveCount(0);
        await page.goto('/mirrorowner/legacy-issues/issues/new');
        await expect(page.getByRole('heading', { name: 'You cannot create issues here' })).toBeVisible();
        continue;
      }
      if (mode === 'legacy') {
        const title = `Issue from legacy collaborator at ${width}px`;
        await page.goto('/mirrorowner/legacy-issues/issues');
        await page.getByRole('link', { name: 'New issue', exact: true }).click();
        const dialog = page.getByRole('dialog', { name: 'New issue' });
        await dialog.getByLabel('Title', { exact: true }).fill(title);
        await dialog.getByRole('button', { name: 'Create issue' }).click();
        await expect(page.getByRole('heading', { name: title })).toBeVisible();
        await page.reload();
        await expect(page.getByRole('heading', { name: title })).toBeVisible();
        continue;
      }
      const issues = '/mirrorowner/intake/issues';
      if (mode === 'repository') {
        const settings = '/mirrorowner/intake/settings/repository';
        const toggle = page.getByRole('checkbox', { name: 'Pause new issues' });
        const save = page.getByRole('button', { name: 'Save visibility and features' });
        await page.goto(settings);
        await expect(toggle).not.toBeChecked();
        await toggle.check();
        await save.click();
        await expect(page.getByText('Changes saved.', { exact: true })).toBeVisible();
        await page.goto(issues);
        await expect(page.getByText('A repository administrator has paused new issues for this repository.', { exact: false })).toBeVisible();
        await expect(page.getByRole('link', { name: 'Existing issue during repository pause', exact: true })).toBeVisible();
        await page.goto(settings);
        await expect(toggle).toBeChecked();
        await toggle.uncheck();
        await save.click();
        await expect(page.getByText('Changes saved.', { exact: true })).toBeVisible();
        await page.goto(`${issues}/new`);
        await expect(page.getByRole('region', { name: 'Issue composer' })).toBeVisible();
        assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true);
        continue;
      }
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
