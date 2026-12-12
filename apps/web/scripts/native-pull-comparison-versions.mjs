import assert from 'node:assert/strict';
import { chromium, expect } from '@playwright/test';

const [origin, repository, pullID, phase] = process.argv.slice(2);
const browser = await chromium.launch({
  ...(process.env.VERSIONLAB_TEST_CHROMIUM ? { executablePath: process.env.VERSIONLAB_TEST_CHROMIUM } : {}),
  args: ['--no-sandbox'],
});
try {
  for (const [width, colorScheme] of [[1440, 'light'], [390, 'dark']]) {
    const session = await browser.newContext({ baseURL: origin, viewport: { width, height: 900 }, colorScheme });
    const auth = await session.request.post('/api/v1/auth/login', {
      headers: { Origin: origin },
      data: { email: 'versionsowner@example.test', password: 'disposable-pull-versions-passphrase' },
    });
    assert.equal(auth.status(), 200);
    const page = await session.newPage();
    await page.goto(`/${repository}/pulls/${pullID}`);
    if (phase === 'cap-blocked') {
      await page.getByRole('button', { name: 'Check merge', exact: true }).click();
      await page.getByRole('button', { name: 'Refresh source revision', exact: true }).click();
      await expect(page.getByRole('alert').filter({ hasText: 'instance limit of 1 diff version' })).toBeVisible();
      console.log(`The cap refusal was visible on the actual PR at ${width}px ${colorScheme}.`);
      await session.close();
      continue;
    }
    if (width === 1440) {
      await page.getByRole('button', { name: 'Check merge', exact: true }).click();
      await page.getByRole('button', { name: 'Merge pull request', exact: true }).click();
      const merge = page.waitForResponse(response =>
        response.request().method() === 'POST' && new URL(response.url()).pathname.endsWith('/merge'));
      await page.getByRole('button', { name: 'Confirm merge', exact: true }).click();
      const response = await merge;
      assert.equal(response.ok(), true, await response.text());
    }
    await expect(page.getByText('merged', { exact: true })).toBeVisible({ timeout: 20_000 });
    await page.getByRole('button', { name: 'Changes', exact: true }).click();
    await expect(page.getByRole('region', { name: 'followup.txt', exact: true })).toBeVisible();
    await page.getByRole('button', { name: 'Diff versions', exact: true }).click();
    const select = page.getByRole('combobox', { name: 'Compare revisions' });
    await expect(select.getByRole('option')).toHaveText(['Current comparison · version 2', 'Version 1 · Pull request opened']);
    await select.selectOption('1');
    await expect(page.getByText('Showing comparison version 1 (read-only).', { exact: false })).toBeVisible();
    await expect(page.getByRole('region', { name: 'first.txt', exact: true })).toBeVisible();
    await expect(page.getByRole('region', { name: 'followup.txt', exact: true })).toHaveCount(0);
    await expect(page.getByRole('button', { name: /^Comment on / })).toHaveCount(0);
    await page.getByRole('button', { name: 'Return to current comparison' }).click();
    await expect(page.getByRole('region', { name: 'followup.txt', exact: true })).toBeVisible();
    assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true);
    await session.close();
    console.log(`Recorded Lore pull comparison remained read-only after merge at ${width}px ${colorScheme}.`);
  }
} finally {
  await browser.close();
}
