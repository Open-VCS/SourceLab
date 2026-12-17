import assert from 'node:assert/strict';
import { createInterface } from 'node:readline/promises';
import { chromium, expect as baseExpect } from '@playwright/test';

const [origin, rawWidth, colorScheme] = process.argv.slice(2);
const expect = baseExpect.configure({ timeout: 12_000 });
const inbox = createInterface({ input: process.stdin });
const mailedCode = new Promise((resolve) => { inbox.once('line', resolve); });
const browser = await chromium.launch({
  args: ['--no-sandbox'],
  ...(process.env.SOURCELAB_TEST_CHROMIUM ? { executablePath: process.env.SOURCELAB_TEST_CHROMIUM } : {}),
});
const password = 'disposable-email-browser-fixture';

try {
  const page = await browser.newPage({ viewport: { width: Number(rawWidth), height: 850 }, colorScheme });
  const signup = await page.request.post(`${origin}/api/v1/auth/register`, {
    headers: { Origin: origin },
    data: { email: 'member@example.test', password, username: 'member' },
  });
  assert.equal(signup.status(), 201);
  await page.goto(`${origin}/@me/preferences`);
  const panel = page.getByRole('region', { name: 'Email verification', exact: true });
  const send = panel.getByRole('button', { name: 'Send verification code', exact: true });
  await expect(send).toBeVisible();
  await expect(panel.getByText('member@example.test')).toBeVisible();
  await send.press('Enter');
  await expect(panel.getByRole('status').filter({ hasText: 'The relay accepted your code.' })).toBeVisible();
  const code = await mailedCode;
  if (!code || code.length !== 43) throw new Error('Disposable relay did not supply an expected verification code.');
  const field = panel.getByLabel('Verification code', { exact: true });
  await expect(field).toBeFocused();
  // Set the emailed secret without writing it into Playwright step/error logs.
  await field.evaluate((element, value) => {
    element.value = value;
    element.dispatchEvent(new Event('input', { bubbles: true }));
  }, code);
  await panel.getByRole('button', { name: 'Verify email', exact: true }).press('Enter');
  await expect(panel.getByText('Your current email is verified.', { exact: true })).toBeFocused();
  await page.reload();
  await expect(panel.getByText('Your current email is verified.', { exact: true })).toBeVisible();

  await page.getByRole('button', { name: 'Change login email', exact: true }).click();
  await page.getByLabel('New login email', { exact: true }).fill('replacement@example.test');
  await page.getByLabel('Current password', { exact: true }).fill(password);
  await page.getByRole('button', { name: 'Save login email', exact: true }).click();
  await expect(panel.getByText('replacement@example.test')).toBeVisible();
  await expect(send).toBeVisible();
  assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true);
  console.log(`Verified and revoked a real SourceLab mailbox through a TLS fixture at ${rawWidth}px ${colorScheme}.`);
} finally {
  inbox.close();
  await browser.close();
}
