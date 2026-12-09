import assert from 'node:assert/strict';
import { chromium, expect } from '@playwright/test';

// Run from TestOfficialBrowserRepositoryPullCreation using an isolated real Lore repository.
const [origin, repository] = process.argv.slice(2);
const browser = await chromium.launch({
  ...(process.env.SOURCELAB_TEST_CHROMIUM ? { executablePath: process.env.SOURCELAB_TEST_CHROMIUM } : {}),
  args: ['--no-sandbox'],
});
const pulls = (slug) => `${origin}/owner/${slug}?view=pulls`;
try {
  for (const [width, colorScheme] of [[1440, 'light'], [390, 'dark']]) {
    const page = await browser.newPage({ viewport: { width, height: 850 }, colorScheme });
    const panel = page.getByRole('region', { name: 'Pull requests' });
    const cta = panel.getByRole('link', { name: 'New pull request', exact: true });
    await page.goto(pulls('starter'));
    await expect(panel.getByText('Push commits to two Lore branches to open a pull request.')).toBeVisible();
    await expect(cta).toHaveCount(0);
    await expect(panel.getByRole('link', { name: 'View branches' })).toHaveAttribute('href', '/owner/starter/branches');
    await page.goto(pulls('archived'));
    await expect(page.getByText('This repository is archived.')).toBeVisible();
    await expect(cta).toHaveCount(0);
    await page.goto(pulls('disabled'));
    await expect(page.getByText('Pull requests are disabled for this repository.')).toBeVisible();
    await expect(cta).toHaveCount(0);
    await page.goto(pulls('native-merge'));
    await expect(cta).toBeVisible();
    if (width === 1440) await expect(panel.getByText('No pull requests in this repository.')).toBeVisible();
    assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true);
    await cta.click();
    await expect(page.getByRole('heading', { name: 'New pull request' })).toBeVisible();
    await expect(page.getByLabel('Repository', { exact: true })).toHaveValue(repository);
    await page.getByLabel('Source branch').selectOption({ label: 'feature' });
    await page.getByLabel('Target branch').selectOption({ label: 'main' });
    const title = `Review native branch from ${width}px`;
    await page.getByLabel('Title').fill(title);
    const result = page.waitForResponse((response) => response.request().method() === 'POST' && response.url().endsWith(`/${repository}/pulls`));
    await page.getByRole('button', { name: 'Create pull request', exact: true }).click();
    assert.equal((await result).status(), 201);
    await expect(page).toHaveURL(/\/dashboard\/pulls\/[a-f0-9-]{36}$/);
    await page.goto(pulls('native-merge'));
    await expect(panel.getByRole('link', { name: title })).toBeVisible();
    await expect(cta).toBeVisible();
    console.log(`stock Lore: repository CTA creates and lists a real pull request at ${width}px ${colorScheme}`);
    await page.close();
  }
  const reader = await browser.newPage({ extraHTTPHeaders: { 'X-Fixture-Actor': 'reader' } });
  await reader.goto(pulls('native-merge'));
  await expect(reader.getByRole('link', { name: 'Review native branch from 390px' })).toBeVisible();
  await expect(reader.getByRole('link', { name: 'New pull request', exact: true })).toHaveCount(0);
  assert.equal((await reader.request.get(`${origin}/api/v1/repos/${repository}/pull-branches`)).status(), 403);
  await reader.close();
} finally {
  await browser.close();
}
