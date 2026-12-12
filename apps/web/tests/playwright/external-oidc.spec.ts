import { expect, type Page, test } from '@playwright/test';

const user = { id: 'd18fd18f-7485-47d7-9999-56136a556e3f', username: 'fern', email: 'fern@example.test', is_admin: false };
const external = '**/api/v1/auth/oidc';

async function shell(page: Page, signedIn: () => boolean) {
  await page.route('**/api/v1/auth/me', (route) => signedIn()
    ? route.fulfill({ json: { user } })
    : route.fulfill({ status: 401, json: { error: 'authentication required' } }));
  await page.route('**/api/v1/instance', (route) => route.fulfill({ json: {
    name: 'VersionLab', allow_public_registration: true, default_repository_visibility: 'private',
  } }));
  await page.route('**/api/v1/preview-plugins', (route) => route.fulfill({ json: { items: [] } }));
  await page.route('**/api/v1/auth/totp', (route) => route.fulfill({ json: { enabled: true, enrollment_available: true } }));
  await page.route('**/api/v1/auth/lore-tokens', (route) => route.fulfill({ json: { tokens: [] } }));
}

test('production surface links an external identity explicitly in desktop preferences', async ({ page, context, baseURL }) => {
  if (!baseURL) throw new Error('Preview URL required');
  await page.setViewportSize({ width: 1440, height: 1040 });
  await page.emulateMedia({ colorScheme: 'light' });
  await shell(page, () => true);
  await context.addCookies([{ name: 'versionlab_csrf', value: 'test-oidc-csrf', url: baseURL }]);
  let pending = false;
  let linked = false;
  await page.route(external, (route) => route.fulfill({ json: { enabled: true, linked, ...(pending ? { pending: 'link' } : {}) } }));
  await page.route(`${external}/start`, (route) => {
    expect(route.request().method()).toBe('POST');
    expect(route.request().headers()['x-csrf-token']).toBe('test-oidc-csrf');
    expect(route.request().postDataJSON()).toEqual({ action: 'link', password: 'local fixture password', factor: '243562' });
    pending = true;
    return route.fulfill({ json: { authorization_url: 'https://idp.example.test/authorize' } });
  });
  await page.route('https://idp.example.test/authorize', (route) => route.fulfill({
    status: 303, headers: { location: `${baseURL}/sign-in?oidc=continue` },
  }));
  await page.route(`${external}/complete`, (route) => {
    expect(route.request().headers()['x-csrf-token']).toBe('test-oidc-csrf');
    expect(route.request().postDataJSON()).toEqual({ action: 'link', factor: '' });
    expect(pending).toBe(true);
    pending = false;
    linked = true;
    return route.fulfill({ status: 204 });
  });
  await page.route(`${external}/unlink`, (route) => {
    expect(route.request().postDataJSON()).toEqual({ password: 'local fixture password', factor: '852615' });
    linked = false;
    return route.fulfill({ status: 204 });
  });

  await page.goto('/@me/preferences');
  const panel = page.getByRole('region', { name: 'External identity' });
  await panel.getByLabel('Current VersionLab password').fill('local fixture password');
  await panel.getByLabel('Authenticator or recovery code (if enabled)').fill('243562');
  await panel.getByRole('button', { name: 'Link external identity', exact: true }).click();
  await page.getByRole('link', { name: 'Finish linking in Preferences' }).click();
  expect(linked).toBe(false);
  await panel.getByRole('button', { name: 'Confirm identity link' }).click();
  await expect(panel.getByRole('status')).toContainText('External identity linked');
  await panel.getByLabel('Current VersionLab password').fill('local fixture password');
  await panel.getByLabel('Authenticator or recovery code (if enabled)').fill('852615');
  await panel.getByRole('button', { name: 'Unlink external identity' }).click();
  await expect(panel.getByRole('button', { name: 'Link external identity', exact: true })).toBeVisible();
  expect(linked).toBe(false);
});

test('production surface preserves local sign-in and completes external login with MFA on mobile', async ({ page, baseURL }) => {
  if (!baseURL) throw new Error('Preview URL required');
  await page.setViewportSize({ width: 390, height: 850 });
  await page.emulateMedia({ colorScheme: 'dark' });
  let pending = false;
  let enabled = false;
  let signedIn = false;
  await shell(page, () => signedIn);
  await page.route(external, (route) => route.fulfill({ json: { enabled, linked: false, ...(pending ? { pending: 'sign_in' } : {}) } }));
  await page.route(`${external}/start`, (route) => {
    expect(route.request().postDataJSON()).toEqual({ action: 'sign_in', password: '', factor: '' });
    pending = true;
    return route.fulfill({ json: { authorization_url: 'https://idp.example.test/authorize' } });
  });
  await page.route('https://idp.example.test/authorize', (route) => route.fulfill({
    status: 303, headers: { location: `${baseURL}/sign-in?oidc=continue` },
  }));
  await page.route(`${external}/complete`, (route) => {
    const { action, factor } = route.request().postDataJSON();
    expect(action).toBe('sign_in');
    if (factor === '') return route.fulfill({ status: 401, json: { code: 'mfa_required', error: 'Local authenticator code required.' } });
    expect(factor).toBe('437981');
    signedIn = true;
    return route.fulfill({ status: 204 });
  });
  await page.goto('/sign-in');
  await expect(page.getByRole('button', { name: 'Sign in', exact: true })).toBeVisible();
  await expect(page.getByRole('button', { name: 'Sign in with external provider' })).toHaveCount(0);
  enabled = true;
  await page.reload();
  await page.getByRole('button', { name: 'Sign in with external provider' }).click();
  const sso = page.getByRole('region', { name: 'External sign-in' });
  await sso.getByRole('button', { name: 'Continue external sign-in' }).click();
  const factor = sso.getByLabel('Authenticator or recovery code');
  await expect(factor).toBeFocused();
  await expect(page.getByRole('button', { name: 'Sign in', exact: true })).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(390);
  await factor.fill('437981');
  await sso.getByRole('button', { name: 'Continue external sign-in' }).click();
  await expect.poll(() => new URL(page.url()).pathname).not.toBe('/sign-in');
  expect(signedIn).toBe(true);
});
