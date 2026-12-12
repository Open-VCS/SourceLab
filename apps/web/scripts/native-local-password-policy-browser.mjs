import assert from 'node:assert/strict';
import { chromium, expect } from '@playwright/test';

const [origin, widthText, colorScheme] = process.argv.slice(2);
const executablePath = process.env.VERSIONLAB_TEST_CHROMIUM;
const browser = await chromium.launch({ args: ['--no-sandbox'], ...(executablePath ? { executablePath } : {}) });
const width = Number(widthText);

try {
  const admin = await browser.newPage({ viewport: { width, height: 850 }, colorScheme });
  const setup = await admin.request.post(origin + '/api/v1/auth/register', {
    headers: { Origin: origin },
    data: { username: 'operator', email: 'operator@fixture.test', password: 'fixture-admin-password' },
  });
  assert.equal(setup.status(), 201);
  await admin.goto(origin + '/admin/settings?section=authentication');
  await admin.getByRole('searchbox', { name: 'Find a setting' }).fill('minimum local password length');
  await admin.getByLabel('Minimum local password length', { exact: true }).fill('18');
  await admin.getByRole('button', { name: /save/i }).click();
  await expect(admin.getByText('Configuration saved and applied.')).toBeVisible();
  assert.equal(await admin.evaluate(() => document.documentElement.scrollWidth), width);

  const guest = await browser.newPage({ viewport: { width, height: 850 }, colorScheme });
  await guest.goto(origin + '/register');
  await guest.getByLabel('Username', { exact: true }).fill('password-test');
  await guest.getByLabel('Email', { exact: true }).fill('tester@fixture.test');
  const password = guest.getByLabel('Password', { exact: true });
  await expect(password).toHaveAttribute('minlength', '18');
  await expect(guest.getByText('Use at least 18 characters.')).toBeVisible();
  const submit = guest.getByRole('button', { name: /create account/i });
  await password.fill('😺'.repeat(17));
  await submit.click();
  await expect(guest.getByRole('alert')).toContainText('use at least 18 characters');
  await password.fill('😺'.repeat(18));
  const request = guest.waitForResponse((response) => response.url().endsWith('/api/v1/auth/register') &&
    response.request().method() === 'POST');
  await submit.click();
  assert.equal((await request).status(), 201);
  assert.equal(await guest.evaluate(() => document.documentElement.scrollWidth), width);
  console.log(`${width}px ${colorScheme}: live admin setting and public guidance agree; 17 Unicode characters rejected, 18 accepted.`);
} finally {
  await browser.close();
}
