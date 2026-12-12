import { createHmac } from 'node:crypto';
import { type BrowserContext, expect, test } from '@playwright/test';

function authenticatorCode(secret: string): string {
  const alphabet = 'ABCDEFGHIJKLMNOPQRSTUVWXYZ234567';
  let bits = 0;
  let buffer = 0;
  const bytes: number[] = [];
  for (const value of secret) {
    buffer = (buffer << 5) | alphabet.indexOf(value);
    bits += 5;
    if (bits >= 8) {
      bits -= 8;
      bytes.push((buffer >>> bits) & 0xff);
    }
  }
  const counter = Buffer.alloc(8);
  counter.writeBigUInt64BE(BigInt(Math.floor(Date.now() / 30_000)));
  const signature = createHmac('sha1', Buffer.from(bytes)).update(counter).digest();
  const offset = signature.readUInt8(signature.length - 1) & 0x0f;
  return String((signature.readUInt32BE(offset) & 0x7fffffff) % 1_000_000).padStart(6, '0');
}

for (const [width, colorScheme] of [[320, 'dark'], [1440, 'light']] as const) {
  test(`real server: email and password changes preserve only the replacement session at ${width}px in ${colorScheme}`, async (
    { page, context, browser, baseURL }, info,
  ) => {
    test.skip(info.project.name !== 'api', 'Requires a real VersionLab server.');
    if (!baseURL) throw new Error('VersionLab URL is required');
    const origin = baseURL;
    const username = `credential-browser-${Date.now().toString(36)}-${width}`;
    const email = `${username}@example.test`;
    const nextEmail = `${username}+new@example.test`;
    const password = 'original-disposable-credential-password';
    const newPassword = 'replacement-disposable-credential-password';
    await page.setViewportSize({ width, height: 900 });
    await page.emulateMedia({ colorScheme });
    const second = await browser.newContext({ baseURL });
    const isolated = await browser.newContext({ baseURL });
    async function post(target: BrowserContext, path: string, data: Record<string, string>) {
      const csrf = (await target.cookies()).find(({ name }) => name === 'versionlab_csrf')?.value;
      return target.request.post(path, { headers: { Origin: origin, ...(csrf ? { 'X-CSRF-Token': csrf } : {}) }, data });
    }
    try {
      const signedUp = await post(context, '/api/v1/auth/register', { username, email, password });
      expect(signedUp.status()).toBe(201);
      const factorStatus = await context.request.get('/api/v1/auth/totp');
      const factorCapabilities = await factorStatus.json() as { enrollment_available: boolean };
      test.skip(!factorCapabilities.enrollment_available, 'Requires a disposable instance configured with a TOTP encryption key.');
      const setup = await post(context, '/api/v1/auth/totp/setup', { password });
      expect(setup.status()).toBe(200);
      const { secret } = await setup.json() as { secret: string };
      const confirmed = await post(context, '/api/v1/auth/totp/confirm', { password, code: authenticatorCode(secret) });
      expect(confirmed.status()).toBe(200);
      const { recovery_codes: codes } = await confirmed.json() as { recovery_codes: string[] };
      expect(codes).toHaveLength(10);
      const [emailProof, passwordProof, signInProof] = codes;
      const otherProof = codes[9];
      if (!emailProof || !passwordProof || !signInProof || !otherProof) throw new Error('Missing fixture recovery codes');
      const other = await post(second, '/api/v1/auth/login', { email, password, mfa_code: otherProof });
      expect(other.status()).toBe(200);
      expect((await isolated.request.get('/api/v1/auth/credentials')).status()).toBe(401);
      const before = (await context.cookies()).find(({ name }) => name === 'versionlab_session')?.value;

      await page.goto('/@me/preferences');
      const settings = page.getByRole('region', { name: 'Sign-in credentials' });
      await expect(settings.getByText(email, { exact: true })).toBeVisible();
      await settings.getByRole('button', { name: 'Change login email' }).click();
      await expect(settings.getByLabel('New login email')).toBeFocused();
      const emailForm = settings.getByRole('form', { name: 'Change login email' });
      await emailForm.getByLabel('New login email').fill(nextEmail.toUpperCase());
      await emailForm.getByLabel('Current password').fill(password);
      await emailForm.getByLabel('Authenticator or recovery code').fill('invalid-code');
      await emailForm.getByRole('button', { name: 'Save login email' }).click();
      await expect(emailForm.getByRole('alert')).toContainText('invalid');
      await expect(settings.getByText(email, { exact: true })).toBeVisible();
      expect((await second.request.get('/api/v1/auth/me')).status()).toBe(200);
      await emailForm.getByLabel('Current password').fill(password);
      await emailForm.getByLabel('Authenticator or recovery code').fill(emailProof);
      await emailForm.getByRole('button', { name: 'Save login email' }).click();
      await expect(settings.getByText(nextEmail, { exact: true })).toBeVisible();
      await expect(settings.getByRole('status')).toHaveText(/Login email changed/);
      expect((await second.request.get('/api/v1/auth/me')).status()).toBe(401);
      expect((await context.cookies()).find(({ name }) => name === 'versionlab_session')?.value).not.toBe(before);
      expect((await context.request.get('/api/v1/auth/me')).status()).toBe(200);

      await settings.getByRole('button', { name: 'Change password' }).click();
      const passwordForm = settings.getByRole('form', { name: 'Change password' });
      await passwordForm.getByLabel('New password', { exact: true }).fill(newPassword);
      await passwordForm.getByLabel('Confirm new password').fill(newPassword);
      await passwordForm.getByLabel('Current password').fill(password);
      await passwordForm.getByLabel('Authenticator or recovery code').fill(passwordProof);
      await passwordForm.getByRole('button', { name: 'Save password' }).click();
      await expect(settings.getByRole('status')).toHaveText(/Password changed/);
      expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
      await page.reload();
      await expect(settings.getByText(nextEmail, { exact: true })).toBeVisible();
      expect((await post(isolated, '/api/v1/auth/login', { email, password: newPassword, mfa_code: signInProof })).status()).toBe(401);
      expect((await post(isolated, '/api/v1/auth/login', { email: nextEmail, password, mfa_code: signInProof })).status()).toBe(401);
      expect((await post(isolated, '/api/v1/auth/login', { email: nextEmail, password: newPassword, mfa_code: signInProof })).status()).toBe(200);
    } finally {
      await second.close();
      await isolated.close();
    }
  });
}
