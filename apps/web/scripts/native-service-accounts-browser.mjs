import assert from 'node:assert/strict';
import { chromium, expect } from '@playwright/test';

const [origin, repoID] = process.argv.slice(2);
const endpoint = '/api/v1/admin/service-accounts';
const browser = await chromium.launch({
  args: ['--no-sandbox'],
  ...(process.env.VERSIONLAB_TEST_CHROMIUM ? { executablePath: process.env.VERSIONLAB_TEST_CHROMIUM } : {}),
});
try {
  for (const [width, colorScheme] of [[1440, 'light'], [390, 'dark']]) {
    const context = await browser.newContext({ baseURL: origin, viewport: { width, height: 850 }, colorScheme });
    const result = await context.request.post('/api/v1/auth/login', { headers: { Origin: origin }, data: {
      email: 'serviceoperator@example.test', password: 'disposable-strong-password',
    } });
    assert.equal(result.status(), 200, await result.text());
    const page = await context.newPage();
    await page.goto('/admin/service-accounts');
    await expect(page.getByRole('heading', { name: 'Service accounts', exact: true })).toBeVisible();
    const nav = page.getByRole('navigation', { name: 'Instance management' });
    if (width === 390) await nav.getByRole('button', { name: /Admin navigation/ }).click();
    await expect(nav.getByRole('link', { name: 'Service accounts' })).toHaveAttribute('aria-current', 'page');
    await page.getByRole('button', { name: 'Add service account' }).click();
    await page.getByRole('combobox', { name: 'Repository' }).selectOption(repoID);
    await page.getByRole('textbox', { name: 'Service account name' }).fill(`build-${width}`);
    const creation = page.waitForResponse(r => r.url().endsWith(`${endpoint}/${repoID}`) && r.request().method() === 'POST');
    await page.getByRole('button', { name: 'Create service account' }).click();
    const created = await creation;
    assert.equal(created.status(), 201, await created.text());
    assert.ok(!('token' in (await created.json())));
    await expect(page.getByText(`Created build-${width}`, { exact: false })).toBeVisible();
    await page.getByRole('searchbox', { name: 'Find a service account' }).fill(`build-${width}`);
    await page.getByRole('button', { name: 'Search', exact: true }).click();
    await expect(page.getByRole('list', { name: 'Service accounts' }).locator('li')).toHaveCount(1);
    await page.getByRole('button', { name: `Disable build-${width}` }).click();
    await expect(page.getByRole('heading', { name: `Disable build-${width}?` })).toBeVisible();
    await page.getByRole('button', { name: 'Disable and revoke', exact: true }).click();
    await expect(page.getByText(`Disabled build-${width}`, { exact: false })).toBeVisible();
    await expect(page.getByRole('list', { name: 'Service accounts' }).locator('li')).toContainText('Disabled');
    await expect(page.getByRole('button', { name: `Disable build-${width}` })).toHaveCount(0);
    assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true);
    await context.close();
    console.log(`Real VersionLab service-account creation, search and revoke verified at ${width}px ${colorScheme}.`);
  }
} finally { await browser.close(); }
