import assert from 'node:assert/strict';
import { chromium, expect } from '@playwright/test';

const [origin] = process.argv.slice(2);
const browser = await chromium.launch({
  args: ['--no-sandbox'],
  ...(process.env.VERSIONLAB_TEST_CHROMIUM ? { executablePath: process.env.VERSIONLAB_TEST_CHROMIUM } : {}),
});
try {
  for (const [width, colorScheme] of [[1440, 'light'], [390, 'dark']]) {
    const page = await browser.newPage({ viewport: { width, height: 850 }, colorScheme });
    await page.goto(`${origin}/issue-owner/issue-shelf/issues`);
    const pager = page.getByRole('navigation', { name: 'Issue pages' });
    const next = pager.getByRole('button', { name: 'Next' });
    const previous = pager.getByRole('button', { name: 'Previous' });
    const row = (number) => page.getByRole('link', { name: `Issue specimen ${number}`, exact: true });
    await expect(pager.getByRole('status')).toHaveText('Page 1 of 2');
    await expect(previous).toBeDisabled();
    await expect(row('27')).toBeVisible();
    await expect(row('01')).toHaveCount(0);

    await next.click();
    await expect(pager.getByRole('status')).toHaveText('Page 2 of 2');
    await expect(next).toBeDisabled();
    await expect(row('01')).toBeVisible();
    await expect(row('27')).toHaveCount(0);
    await previous.click();
    await expect(pager.getByRole('status')).toHaveText('Page 1 of 2');
    await expect(row('27')).toBeVisible();

    await next.click();
    await expect(pager.getByRole('status')).toHaveText('Page 2 of 2');
    await page.getByRole('searchbox', { name: 'Search issues' }).fill('specimen 27');
    await page.getByRole('button', { name: 'Search', exact: true }).click();
    await expect(row('27')).toBeVisible();
    await expect(pager).toHaveCount(0);
    assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true);
    await page.close();
    console.log(`Real VersionLab issue pagination at ${width}px ${colorScheme}: 27 issues, forward/back, filter reset, no horizontal overflow.`);
  }
} finally {
  await browser.close();
}
