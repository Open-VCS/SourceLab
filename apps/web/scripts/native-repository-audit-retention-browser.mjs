import assert from 'node:assert/strict';
import { chromium, expect } from '@playwright/test';

const [origin, email, password] = process.argv.slice(2);
const executablePath = process.env.SOURCELAB_TEST_CHROMIUM;
const browser = await chromium.launch(executablePath ? { executablePath } : {});
const setting = 'Repository audit history retention';
const route = origin + '/admin/settings?section=logging';

async function signIn(viewport) {
  const page = await browser.newPage({ viewport });
  await page.goto(origin + '/sign-in');
  await page.getByLabel('Email').fill(email);
  await page.getByLabel('Password').fill(password);
  const signed = page.waitForResponse((r) => r.url().endsWith('/api/v1/auth/login'));
  await page.getByRole('button', { name: 'Sign in', exact: true }).click();
  assert.equal((await signed).status(), 200);
  await page.goto(route);
  return page;
}

async function save(page, value) {
  const field = page.getByLabel(setting);
  await field.fill(String(value));
  const saved = page.waitForResponse((r) => r.url().endsWith('/api/v1/admin/configuration') && r.request().method() === 'PATCH');
  await page.getByRole('button', { name: 'Save changes' }).click();
  const response = await saved;
  assert.equal(response.status(), 200);
  assert.deepEqual(response.request().postDataJSON().changes, { 'logging.repository_audit_retention_days': value });
  await expect(page.getByText('No unsaved changes')).toBeVisible();
}

try {
  const desktop = await signIn({ width: 1440, height: 900 });
  const initial = desktop.getByLabel(setting);
  await expect(initial).toHaveValue('0');
  await expect(initial).toHaveAccessibleDescription(/Permanently deletes repository audit events/);
  await save(desktop, 30);

  const phone = await signIn({ width: 390, height: 844 });
  const persisted = phone.getByLabel(setting);
  await expect(persisted).toHaveValue('30');
  await save(phone, 0);
  await phone.reload();
  await expect(persisted).toHaveValue('0');
  assert.equal(await phone.evaluate(() => document.documentElement.scrollWidth), 390);
  console.log('Desktop saved opt-in retention; mobile read the saved policy and disabled it.');
} finally {
  await browser.close();
}
