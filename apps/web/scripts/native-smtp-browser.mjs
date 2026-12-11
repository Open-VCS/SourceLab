import assert from 'node:assert/strict';
import { chromium, expect as baseExpect } from '@playwright/test';

const [origin, rawWidth, colorScheme] = process.argv.slice(2);
const expect = baseExpect.configure({ timeout: 12_000 });
const browser = await chromium.launch({
  args: ['--no-sandbox'],
  ...(process.env.SOURCELAB_TEST_CHROMIUM
    ? { executablePath: process.env.SOURCELAB_TEST_CHROMIUM }
    : {}),
});
const device = { viewport: { width: Number(rawWidth), height: 850 }, colorScheme };
const password = 'disposable-smtp-browser-fixture';
const path = '/api/v1/admin/smtp/test';

async function register(page, username) {
  const res = await page.request.post(`${origin}/api/v1/auth/register`, {
    headers: { Origin: origin },
    data: { email: `${username}@example.test`, password, username },
  });
  assert.equal(res.status(), 201, await res.text());
}

try {
  const admin = await browser.newPage(device);
  const member = await browser.newPage(device);
  await register(admin, 'operator');
  await register(member, 'member');
  await member.goto(`${origin}/admin/settings`);
  await expect(member.getByRole('alert')).toContainText('Only an instance administrator');
  await expect(member.getByRole('button', { name: 'Send test email' })).toHaveCount(0);
  const csrf = (await member.context().cookies()).find((cookie) => cookie.name === 'sourcelab_csrf');
  assert.ok(csrf);
  const denial = await member.request.post(origin + path, {
    headers: { Origin: origin, 'X-CSRF-Token': csrf.value },
    data: { confirm_email: 'member@example.test' },
  });
  assert.equal(denial.status(), 403);
  await admin.goto(`${origin}/admin/settings`);
  if (device.viewport.width < 600) {
    await admin.getByLabel('Configuration section', { exact: true }).selectOption('smtp');
  } else {
    await admin.getByRole('button', { name: /^SMTP\s+\d/ }).click();
  }
  const send = admin.getByRole('button', { name: 'Send test email' });
  await expect(send).toBeVisible();
  const settings = await admin.request.get(`${origin}/api/v1/admin/configuration`);
  assert.ok(!(await settings.text()).includes('browser-only-private-fixture-'));
  await send.click();
  await expect(admin.getByText('operator@example.test', { exact: true })).toBeVisible();
  await admin.getByRole('button', { name: 'Cancel', exact: true }).click();
  await send.click();
  const post = admin.waitForResponse((r) => r.url() === origin + path && r.request().method() === 'POST');
  await admin.getByRole('button', { name: 'Confirm and send' }).click();
  const submitted = await post;
  assert.equal(submitted.status(), 204);
  assert.deepEqual(submitted.request().postDataJSON(), { confirm_email: 'operator@example.test' });
  await expect(admin.getByRole('status').filter({ hasText: 'The SMTP relay accepted the test message.' })).toBeVisible();
  assert.equal(await admin.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true);
  console.log(`Real SourceLab SMTP consent and relay acceptance verified at ${rawWidth}px ${colorScheme}.`);
} finally {
  await browser.close();
}
