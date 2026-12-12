import assert from 'node:assert/strict';
import { chromium, expect } from '@playwright/test';

const [origin, limit] = process.argv.slice(2);
const browser = await chromium.launch({
  ...(process.env.VERSIONLAB_TEST_CHROMIUM ? { executablePath: process.env.VERSIONLAB_TEST_CHROMIUM } : {}),
  args: ['--no-sandbox'],
});
try {
  for (const [width, colorScheme] of [[1440, 'light'], [390, 'dark']]) {
    const page = await browser.newPage({ baseURL: origin, viewport: { width, height: 900 }, colorScheme });
    await page.goto('/owner/native-merge/pulls/new');
    await page.getByLabel('Source branch').selectOption({ label: 'feature' });
    await page.getByLabel('Target branch').selectOption({ label: 'main' });
    await page.getByLabel('Title').fill('The two-parent history exceeds the instance limit');
    await page.getByRole('button', { name: 'Create pull request', exact: true }).click();
    await expect(page.locator('#pull-create-error')).toContainText(`instance limit of ${limit} source-only commits`);
    await expect(page.getByLabel('Title')).toHaveValue('The two-parent history exceeds the instance limit');
    await expect(page).toHaveURL(/\/owner\/native-merge\/pulls\/new$/);
    assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true);
    await page.close();
    console.log(`Real Lore pull admission explained the commit cap and kept the draft at ${width}px ${colorScheme}.`);
  }
} finally {
  await browser.close();
}
