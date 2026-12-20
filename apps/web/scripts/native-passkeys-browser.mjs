import assert from 'node:assert/strict';
import { createHmac } from 'node:crypto';
import { chromium, expect } from '@playwright/test';
import { themeToken } from '../tests/playwright/theme-token.ts';

const [origin, width, colorScheme] = process.argv.slice(2);
const base = '/api/v1/auth/passkeys';
// Produce the test authenticator's RFC 6238 code for the server-generated secret.
function currentAuthenticatorCode(secret) {
  let value = 0;
  let bits = 0;
  const bytes = [];
  for (const char of secret.replace(/=+$/, '')) {
    value = (value << 5) | 'ABCDEFGHIJKLMNOPQRSTUVWXYZ234567'.indexOf(char);
    bits += 5;
    if (bits >= 8) {
      bits -= 8;
      bytes.push((value >> bits) & 255);
    }
  }
  const counter = Buffer.alloc(8);
  counter.writeBigUInt64BE(BigInt(Math.floor(Date.now() / 30_000)));
  const digest = createHmac('sha1', Buffer.from(bytes)).update(counter).digest();
  return String((digest.readUInt32BE(digest.at(-1) & 15) & 0x7fffffff) % 1_000_000).padStart(6, '0');
}
const browser = await chromium.launch({
  args: ['--no-sandbox'],
  ...(process.env.SOURCELAB_TEST_CHROMIUM ? { executablePath: process.env.SOURCELAB_TEST_CHROMIUM } : {}),
});
try {
  const context = await browser.newContext({ baseURL: origin, viewport: { width: Number(width), height: 850 }, colorScheme });
  const page = await context.newPage();
  const cdp = await context.newCDPSession(page);
  await cdp.send('WebAuthn.enable');
  await cdp.send('WebAuthn.addVirtualAuthenticator', { options: {
    protocol: 'ctap2', transport: 'internal', hasResidentKey: true,
    hasUserVerification: true, isUserVerified: true, automaticPresenceSimulation: true,
  } });
  const headers = { Origin: origin };
  const password = 'disposable-browser-passkey-password';
  const issued = await context.request.post('/api/v1/auth/register', { headers,
    data: { username: 'passkey-operator', email: 'passkey@example.test', password },
  });
  assert.equal(issued.status(), 201, await issued.text());
  async function csrfHeaders() {
    const csrf = (await context.cookies()).find(c => c.name === 'sourcelab_csrf');
    assert.ok(csrf);
    return { ...headers, 'X-CSRF-Token': csrf.value };
  }
  let recoveryCodes;
  if (colorScheme === 'dark') {
    const totp = '/api/v1/auth/totp';
    const setup = await context.request.post(totp + '/setup', { headers: await csrfHeaders(), data: { password } });
    assert.equal(setup.status(), 200, await setup.text());
    const { secret } = await setup.json();
    const confirmation = await context.request.post(totp + '/confirm', { headers: await csrfHeaders(),
      data: { password, code: currentAuthenticatorCode(secret) },
    });
    assert.equal(confirmation.status(), 200, await confirmation.text());
    recoveryCodes = (await confirmation.json()).recovery_codes;
    assert.ok(recoveryCodes.length >= 3);
  }
  const forbidden = await context.request.post(base + '/enroll/start', { headers,
    data: { name: 'Unauthorized', current_password: password },
  });
  assert.equal(forbidden.status(), 403);
  await page.goto('/admin/users');
  await page.getByRole('button', { name: 'Account menu for passkey-operator' }).click();
  await expect(page.getByRole('menuitem', { name: 'Administration', exact: true })).toHaveAttribute('href', '/admin');
  await expect(page.getByRole('menuitem', { name: 'Server settings', exact: true })).toHaveCount(0);
  await page.keyboard.press('Escape');
  const createUser = page.getByRole('button', { name: 'Create user', exact: true });
  await createUser.click();
  const createDialog = page.getByRole('dialog', { name: 'Create user' });
  await expect(createDialog).toHaveClass(/overlay-glass/);
  await expect(createDialog).toHaveCSS('color', await themeToken(page, 'color', '--color-ink-1'));
  await expect(createDialog.getByLabel('Username', { exact: true })).toHaveCSS('background-color', await themeToken(page, 'background-color', '--color-surface-2'));
  await page.mouse.click(2, 2);
  await expect(createDialog).toBeHidden();
  await expect(createUser).toBeFocused();

  await page.goto('/@me/preferences');
  const passkeys = page.getByRole('region', { name: 'Passkeys', exact: true });
  const loreToken = page.getByRole('region', { name: 'Authentication token', exact: true });
  const name = passkeys.getByLabel('Passkey name');
  const tokenName = loreToken.getByLabel('Token name');
  await expect(name).toBeVisible();
  await expect(tokenName).toBeVisible();
  const controlStyle = field => field.evaluate(element => {
    const style = getComputedStyle(element);
    return [element.getBoundingClientRect().width, style.minHeight, style.padding, style.border,
      style.borderRadius, style.backgroundColor, style.color, style.fontFamily, style.fontSize];
  });
  assert.deepEqual(await controlStyle(name), await controlStyle(tokenName), 'Passkey and Lore token inputs use the same style and width');
  assert.deepEqual(await controlStyle(passkeys.getByLabel('Current password')), await controlStyle(tokenName), 'Password fields use the shared input style');
  const cardStyle = card => card.evaluate(element => {
    const style = getComputedStyle(element);
    const heading = getComputedStyle(element.querySelector('h2'));
    return [style.padding, style.border, style.borderRadius, style.backgroundColor, heading.fontSize, heading.fontWeight];
  });
  assert.deepEqual(await cardStyle(passkeys), await cardStyle(loreToken), 'Cards and headings use one settings style');
  await name.focus();
  await expect(name).toHaveCSS('outline-style', 'solid');
  await name.fill('Browser security key');
  await passkeys.getByLabel('Current password').fill(password);
  if (recoveryCodes) await passkeys.getByLabel('Authenticator or recovery code').fill(recoveryCodes[0]);
  await passkeys.getByRole('button', { name: 'Add passkey', exact: true }).click();
  await expect(passkeys.getByText('Passkey added.')).toBeVisible();
  assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true);
  const list = await context.request.get(base);
  const items = (await list.json()).items;
  assert.equal(items.length, 1);
  assert.ok(!('credential' in items[0]));

  const signedOut = await context.request.post('/api/v1/auth/logout', { headers: await csrfHeaders() });
  assert.ok(signedOut.ok(), await signedOut.text());
  await page.goto('/sign-in');
  const wrong = await context.request.post(base + '/login/start', { headers: { Origin: 'https://wrong.example.test' } });
  assert.equal(wrong.status(), 403);
  const finish = page.waitForResponse(r => r.url() === origin + base + '/login/finish');
  await page.getByRole('button', { name: 'Sign in with a passkey' }).click();
  let result = await finish;
  if (recoveryCodes) {
    assert.equal(result.status(), 401);
    assert.equal((await result.json()).code, 'mfa_required');
    assert.equal((await context.request.get('/api/v1/auth/me')).status(), 401);
    const factor = page.getByLabel('Authenticator or recovery code');
    await expect(factor).toBeVisible();
    await factor.fill(recoveryCodes[1]);
    const verified = page.waitForResponse(r => r.url() === origin + base + '/login/finish');
    await page.getByRole('button', { name: 'Verify second factor' }).click();
    result = await verified;
  }
  assert.equal(result.status(), 200, await result.text());
  await page.waitForURL(url => url.pathname !== '/sign-in');
  assert.equal((await context.request.get('/api/v1/auth/me')).status(), 200);
  const replay = await context.request.post(base + '/login/finish', { headers, data: result.request().postDataJSON() });
  assert.equal(replay.status(), 401);

  await page.goto('/@me/preferences');
  await passkeys.getByRole('button', { name: 'Remove Browser security key' }).click();
  await passkeys.getByLabel('Current password').fill(password);
  if (recoveryCodes) await passkeys.getByLabel('Authenticator or recovery code').fill(recoveryCodes[2]);
  await passkeys.getByRole('button', { name: 'Confirm removal' }).click();
  await expect(passkeys.getByText('Passkey removed.')).toBeVisible();
  assert.equal((await (await context.request.get(base)).json()).items.length, 0);
  const stillSignedIn = await context.request.get('/api/v1/auth/me');
  assert.equal(stillSignedIn.status(), 200);
  console.log(`Shared settings styling and account modal dismissal verified at ${width}px ${colorScheme}.`);
  console.log(`Real SourceLab passkey enrollment, passwordless sign-in${recoveryCodes ? ' with required second factor' : ''}, replay rejection and removal verified at ${width}px ${colorScheme}.`);
} finally {
  await browser.close();
}
