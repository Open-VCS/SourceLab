import { expect, test } from '@playwright/test';

const account = (id: string, username: string, is_admin: boolean) => ({
  id, username, is_admin, email: `${username}@example.test`, suspended: false,
  display_name: '', owned_repository_count: 0, created_at: '2026-12-10T00:00:00Z',
});

for (const [width, colorScheme] of [[1440, 'light'], [390, 'dark']] as const) {
  test(`admin account security uses current proof and explicit target confirmation at ${width}`, async ({ page, context, baseURL }) => {
    if (!baseURL) throw new Error('Preview URL required');
    await context.addCookies([{ name: 'versionlab_csrf', value: 'security-fixture', url: baseURL }]);
    await page.setViewportSize({ width, height: 844 });
    await page.emulateMedia({ colorScheme });
    const admin = account('00000000-0000-4000-8000-000000000001', 'instance-owner', true);
    const member = account('00000000-0000-4000-8000-000000000002', 'member', false);
    await page.route('**/api/v1/auth/me', (route) => route.fulfill({ json: { user: admin } }));
    await page.route('**/api/v1/instance', (route) => route.fulfill({ json: {
      name: 'VersionLab', allow_public_registration: false, default_repository_visibility: 'private',
    } }));
    await page.route('**/api/v1/admin/users?*', (route) => route.fulfill({ json: { total: 2, per_page: 25, page: 1, users: [admin, member] } }));
    let failed = false;
    let reset = false;
    let changedEmail = false;
    let disabledFactor = false;
    await page.route(`**/api/v1/admin/users/${member.id}/credentials`, (route) => {
      if (route.request().method() === 'GET') return route.fulfill({ json: {
        actor_can_reauthenticate: true, actor_requires_factor: true,
        target_has_local_password: true, target_has_web_factor: !disabledFactor, target_linked_provider: false,
      } });
      const request = route.request();
      expect(request.headers()['x-csrf-token']).toBe('security-fixture');
      const input = request.postDataJSON();
      expect(input.current_password).toBe('fixture-administrator-password');
      if (input.code === 'invalid-code') {
        failed = true;
        return route.fulfill({ status: 401, json: { code: 'mfa_invalid', error: 'Invalid authenticator or recovery code.' } });
      }
      expect(input.code).toBe('123456');
      if (input.new_password) {
        expect(input).toHaveProperty('new_password', 'fixture-user-replacement-password');
        reset = true;
      } else if (input.email) {
        expect(input).toHaveProperty('email', 'updated@example.test');
        member.email = input.email;
        changedEmail = true;
      } else {
        expect(input).toHaveProperty('disable_totp', true);
        disabledFactor = true;
      }
      return route.fulfill({ status: 204 });
    });
    await page.goto('/admin/users');
    const action = page.getByRole('group', { name: 'Actions for @member' }).getByRole('button', { name: 'Account security' });
    await action.click({ timeout: 25_000 });
    const dialog = page.getByRole('dialog', { name: 'Account security' });
    await expect(dialog).toHaveClass(/overlay-glass/);
    await expect(dialog).toHaveCSS('color', colorScheme === 'dark' ? 'rgb(240, 243, 245)' : 'rgb(21, 35, 45)');
    await expect(dialog.getByLabel('Security action')).toBeVisible();
    await page.mouse.click(2, 2);
    await expect(dialog).toBeHidden();
    await action.click();
    const proof = dialog.getByLabel('Your administrator password');
    const factor = dialog.getByLabel('Your authenticator or recovery code');
    const confirmation = dialog.getByRole('checkbox', { name: 'Confirm this security change for @member' });
    const apply = dialog.getByRole('button', { name: 'Apply security change' });
    const choose = (value: string) => dialog.getByLabel('Security action').selectOption(value);
    const authorise = async (code: string) => {
      await proof.fill('fixture-administrator-password');
      await factor.fill(code);
      await confirmation.check();
      await apply.click();
    };
    await choose('password');
    await expect(dialog.getByText('not a one-time password', { exact: false })).toBeVisible();
    await expect(apply).toBeDisabled();
    const replacement = dialog.getByLabel('Replacement password', { exact: true });
    await replacement.fill('fixture-user-replacement-password');
    await authorise('invalid-code');
    await expect(dialog.getByRole('alert')).toHaveText('Invalid authenticator or recovery code.');
    await expect(proof).toHaveValue('');
    await expect(replacement).toHaveValue('');
    await replacement.fill('fixture-user-replacement-password');
    await authorise('123456');
    await expect(page.getByText('Password replaced.', { exact: false })).toBeVisible();
    expect(failed && reset).toBe(true);
    await action.click();
    await choose('email');
    await dialog.getByLabel('New login email').fill('updated@example.test');
    await authorise('123456');
    await expect(page.getByText('updated@example.test', { exact: true })).toBeVisible();
    expect(changedEmail).toBe(true);
    await action.click();
    await choose('factor');
    await expect(dialog.getByText('does not change MFA at an external identity provider', { exact: false })).toBeVisible();
    await authorise('123456');
    await expect(page.getByText('VersionLab authenticator disabled.', { exact: false })).toBeVisible();
    expect(disabledFactor).toBe(true);
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
  });
}
