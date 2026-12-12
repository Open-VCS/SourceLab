import assert from 'node:assert/strict';
import { chromium, expect } from '@playwright/test';

const [origin, width, colorScheme] = process.argv.slice(2);
const opts = { args: ['--no-sandbox'], ...(process.env.VERSIONLAB_TEST_CHROMIUM ? { executablePath: process.env.VERSIONLAB_TEST_CHROMIUM } : {}) };
const browser = await chromium.launch(opts);
const password = 'disposable-terms-browser-password';
const config = '/api/v1/admin/configuration';
const policy = '/api/v1/auth/terms';
try {
  const viewport = { width: Number(width), height: 850 };
  const admin = await browser.newContext({ baseURL: origin, viewport, colorScheme });
  const member = await browser.newContext({ baseURL: origin, viewport, colorScheme });
  for (const [context, username] of [[admin,'terms-admin'],[member,'terms-member']]) {
    const response = await context.request.post('/api/v1/auth/register', { headers: { Origin: origin }, data: { username, email: `${username}@fixture.test`, password } });
    assert.equal(response.status(), 201, await response.text());
  }
  const settings = await admin.newPage();
  await settings.goto('/admin/settings?section=authentication');
  await expect(settings.getByRole('heading', { name: 'Server settings', exact: true })).toBeVisible();
  const documentInput = settings.getByLabel('Terms of Service and Privacy Policy', { exact: true });
  await documentInput.fill('## Policy fixture\n\nRead the **test notice**. ![External image](https://pixels.example.test/terms.gif)');
  await settings.getByRole('checkbox', { name: 'Require acceptance of terms and privacy policy' }).check();
  const save = settings.waitForResponse(r => r.url().endsWith(config) && r.request().method() === 'PATCH');
  await settings.getByRole('button', { name: 'Save changes' }).click();
  const saved = await save;
  assert.equal(saved.status(), 200, await saved.text());

  async function acceptOn(page) {
    await expect(page.getByRole('heading', { name: 'Terms of Service and Privacy Policy', exact: true })).toBeVisible();
    await expect(page.getByRole('heading', { name: 'Policy fixture', exact: true })).toBeVisible();
    await expect(page.getByText('test notice', { exact: true })).toBeVisible();
    await expect(page.locator('img[src*="pixels.example.test"]')).toHaveCount(0);
    assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true);
    const accept = page.getByRole('button', { name: 'Accept and continue' });
    await expect(accept).toBeDisabled();
    await page.getByRole('checkbox', { name: 'I accept the Terms of Service and Privacy Policy.' }).check();
    const consent = page.waitForResponse(r => r.url().endsWith(policy) && r.request().method() === 'POST');
    await accept.click();
    const response = await consent;
    assert.equal(response.status(), 204);
    await page.waitForURL(url => url.pathname !== '/terms');
  }

  await settings.goto('/admin/settings');
  await expect(settings).toHaveURL(/\/terms$/);
  await acceptOn(settings);
  const page = await member.newPage();
  const blocked = await member.request.get('/api/v1/repos');
  assert.equal(blocked.status(), 403);
  assert.equal((await blocked.json()).code, 'web_policy_acceptance_required');
  await page.goto('/explore');
  await expect(page).toHaveURL(/\/terms$/);
  await acceptOn(page);
  const receipt = await member.request.get(policy);
  assert.equal((await receipt.json()).accepted, true);
  const stillAdmin = await admin.request.get(config);
  assert.equal(stillAdmin.status(), 200);
  console.log(`Real VersionLab policy publication, server gating and explicit consent verified at ${width}px ${colorScheme}.`);
} finally { await browser.close(); }
