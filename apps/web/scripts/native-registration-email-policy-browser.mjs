import assert from 'node:assert/strict';
import { chromium, expect } from '@playwright/test';

const [origin, widthText, colorScheme] = process.argv.slice(2);
const executablePath = process.env.VERSIONLAB_TEST_CHROMIUM;
const browser = await chromium.launch({ args: ['--no-sandbox'], ...(executablePath ? { executablePath } : {}) });
const password = 'disposable-registration-fixture-password';
const width = Number(widthText);
try {
  const admin = await browser.newPage({ viewport: { width, height: 850 }, colorScheme });
  const created = await admin.request.post(origin + '/api/v1/auth/register', {
    headers: { Origin: origin },
    data: { username: 'policy-admin', email: 'bootstrap@fixture.test', password },
  });
  assert.equal(created.status(), 201, await created.text());

  await admin.goto(origin + '/admin/settings?section=authentication');
  await admin.getByRole('searchbox', { name: 'Find a setting' }).fill('registration email');
  await admin.getByRole('textbox', { name: 'Allowed registration email domains', exact: true }).fill('studio.example');
  await admin.getByRole('textbox', { name: 'Blocked registration email domains', exact: true }).fill('blocked.example');
  await admin.getByRole('textbox', { name: 'Registration email pattern', exact: true }).fill('[a-z]+@studio\\.example');
  await admin.getByRole('button', { name: /save/i }).click();
  await expect(admin.getByText('Configuration saved and applied.')).toBeVisible();
  assert.equal(await admin.evaluate(() => document.documentElement.scrollWidth), width);

  const anonymous = await browser.newPage({ viewport: { width, height: 850 }, colorScheme });
  await anonymous.goto(origin + '/register');
  await anonymous.getByLabel('Username', { exact: true }).fill('test-user');
  await anonymous.getByLabel('Password', { exact: true }).fill(password);
  const email = anonymous.getByLabel('Email', { exact: true });
  const submit = anonymous.getByRole('button', { name: /create account/i });
  for (const address of ['test@blocked.example', 'test+alt@studio.example']) {
    await email.fill(address);
    await submit.click();
    await expect(anonymous.getByRole('alert')).toContainText('This email address is not permitted for registration on this instance.');
  }
  await email.fill('TEST@STUDIO.EXAMPLE');
  const success = anonymous.waitForResponse((response) => response.url().endsWith('/api/v1/auth/register') &&
    response.request().method() === 'POST');
  await submit.click();
  assert.equal((await success).status(), 201);
  assert.equal(await anonymous.evaluate(() => document.documentElement.scrollWidth), width);
  console.log(`${width}px ${colorScheme}: admin settings applied without restart; blocked domain and nonmatching address denied; permitted address registered.`);
} finally {
  await browser.close();
}
