import { expect, test } from '@playwright/test';
import type { AdminAccount } from '../../src/lib/api/admin-users';

const id = (value: number) => `00000000-0000-4000-8000-${String(value).padStart(12, '0')}`;
const account = (n: number, name: string, admin = false): AdminAccount => ({
  id: id(n), username: name, display_name: '', email: `${name}@example.test`, is_admin: admin,
  suspended: false, owned_repository_count: 0, created_at: '2026-12-10T00:00:00Z',
});

for (const [width, colorScheme] of [[1440, 'light'], [390, 'dark']] as const) {
  test(`instance Users create, search, page, change roles and manage access at ${width}`, async ({ page, context, baseURL }) => {
    if (!baseURL) throw Error('Preview URL is required');
    await page.setViewportSize({ width, height: 844 });
    await page.emulateMedia({ colorScheme });
    await context.addCookies([{ name: 'versionlab_csrf', value: 'users-fixture', url: baseURL }]);
    const admin = account(1, 'fixture-admin', true);
    const owned = { ...account(2, 'owner'), owned_repository_count: 2 };
    const members = [admin, owned, ...Array.from({ length: 24 }, (_, n) => account(n + 3, `contributor-${n}`))];
    let mutations = 0;
    await page.route('**/api/v1/auth/me', (route) => route.fulfill({ json: { user: admin } }));
    await page.route('**/api/v1/instance', (route) => route.fulfill({
      json: { name: 'VersionLab', allow_public_registration: false, default_repository_visibility: 'private' },
    }));
    await page.route('**/api/v1/admin/users**', async (route) => {
      const request = route.request();
      const url = new URL(request.url());
      if (request.method() === 'GET' && url.pathname.endsWith('/credentials')) {
        return route.fulfill({ json: { actor_can_reauthenticate: true, actor_requires_factor: true, target_has_local_password: true, target_has_web_factor: false, target_linked_provider: false } });
      }
      if (request.method() === 'GET') {
        const filter = url.searchParams.get('query')?.toLowerCase() ?? '';
        const number = Number(url.searchParams.get('page'));
        const size = Number(url.searchParams.get('per_page'));
        const found = members.filter((row) => (row.username + row.email).includes(filter));
        return route.fulfill({ json: { users: found.slice((number - 1) * size, number * size), total: found.length, page: number, per_page: size } });
      }
      expect(request.headers()['x-csrf-token']).toBe('users-fixture');
      mutations++;
      if (request.method() === 'POST') {
        expect(request.postDataJSON()).toEqual({
          username: 'new-user', email: 'new-user@example.test', password: 'temporary_fixture_pass', is_admin: false,
        });
        const created = account(42, 'new-user');
        members.push(created);
        return route.fulfill({ status: 201, json: created });
      }
      const target = members.find((row) => url.pathname.includes(row.id));
      if (!target) return route.fulfill({ status: 404, json: { error: 'User not found' } });
      if (request.method() === 'PATCH') {
        Object.assign(target, request.postDataJSON());
        return route.fulfill({ json: target });
      }
      if (target.username === 'owner') {
        return route.fulfill({ status: 409, json: { error: 'User owns repositories' } });
      }
      expect(request.postDataJSON()).toEqual({
        confirmation: 'new-user', current_password: 'fixture-admin-delete-password', code: '123456',
      });
      members.splice(members.indexOf(target), 1);
      return route.fulfill({ status: 204 });
    });

    await page.goto('/admin/users');
    await expect(page.getByRole('heading', { name: 'Users', exact: true })).toBeVisible();
    await expect(page.getByRole('button', { name: 'Change username', exact: true })).toBeVisible({ timeout: 25_000 });
    await expect(page.getByRole('group', { name: 'Actions for @fixture-admin' })).toHaveCount(0);
    const create = page.getByRole('button', { name: 'Create user' });
    await expect(create).toHaveCSS('background-color', colorScheme === 'dark' ? 'rgb(100, 216, 203)' : 'rgb(7, 94, 88)');
    await expect(create).toHaveCSS('color', colorScheme === 'dark' ? 'rgb(11, 13, 16)' : 'rgb(245, 247, 250)');
    await expect(page.getByRole('list', { name: 'Accounts' }).getByRole('listitem').first())
      .toHaveCSS('background-color', colorScheme === 'dark' ? 'rgb(17, 21, 26)' : 'rgb(255, 255, 255)');

    await expect(page.getByText('Transfer or delete owned repositories', { exact: false })).toBeVisible();
    await page.getByRole('button', { name: 'Next' }).click();
    await expect(page.getByText('@contributor-23', { exact: true })).toBeVisible();
    await expect(page.getByText('Page 2 of 2')).toBeVisible();
    const search = page.getByRole('searchbox', { name: 'Search by username or email' });
    await search.fill('not-found');
    await search.press('Enter');
    await expect(page.getByText('No accounts match your search.')).toBeVisible();
    await page.getByRole('button', { name: 'Create user' }).click();
    const dialog = page.getByRole('dialog');
    await expect(dialog).toHaveClass(/overlay-glass/);
    await expect(dialog).toHaveCSS('color', colorScheme === 'dark' ? 'rgb(240, 243, 245)' : 'rgb(21, 35, 45)');
    await expect(dialog.getByLabel('Username', { exact: true })).toHaveCSS('background-color', colorScheme === 'dark' ? 'rgb(15, 18, 22)' : 'rgb(240, 244, 247)');
    await dialog.getByRole('heading', { name: 'Create user' }).click();
    await expect(dialog).toBeVisible();
    await page.mouse.click(2, 2);
    await expect(dialog).toBeHidden();
    await expect(page.getByRole('button', { name: 'Create user' })).toBeFocused();
    await page.getByRole('button', { name: 'Create user' }).click();
    await dialog.getByLabel('Username', { exact: true }).fill('new-user');
    await dialog.getByLabel('Email', { exact: true }).fill('new-user@example.test');
    await dialog.getByLabel('Initial password').fill('temporary_fixture_pass');
    await dialog.getByRole('button', { name: 'Create account' }).click();
    await expect(page.getByText('Created @new-user.')).toBeVisible();
    await search.fill('NEW-USER@EXAMPLE.TEST');
    await search.press('Enter');
    const actions = page.getByRole('group', { name: 'Actions for @new-user' });
    await actions.getByRole('button', { name: 'Edit display name' }).click();
    await dialog.getByLabel('Display name', { exact: true }).fill('New Contributor');
    await dialog.getByRole('button', { name: 'Save display name' }).click();
    await expect(page.getByText('New Contributor', { exact: true })).toBeVisible();
    await actions.getByRole('button', { name: 'Make admin' }).click();
    await expect(dialog.getByText('Grants full instance administration', { exact: false })).toBeVisible();
    await dialog.getByRole('button', { name: 'Cancel' }).click();
    expect(mutations).toBe(2);
    await actions.getByRole('button', { name: 'Make admin' }).click();
    await dialog.getByRole('button', { name: 'Grant administrator access' }).click();
    await expect(actions.getByRole('button', { name: 'Remove admin' })).toBeVisible();
    await actions.getByRole('button', { name: 'Suspend' }).click();
    await dialog.getByRole('button', { name: 'Suspend account' }).click();
    await expect(page.getByText('Suspended', { exact: true })).toBeVisible();
    await actions.getByRole('button', { name: 'Restore' }).click();
    await dialog.getByRole('button', { name: 'Restore access' }).click();
    await expect(actions.getByRole('button', { name: 'Suspend' })).toBeVisible();
    await actions.getByRole('button', { name: 'Delete' }).click();
    await expect(dialog.getByRole('button', { name: 'Delete account' })).toBeDisabled();
    await dialog.getByLabel('Type the username', { exact: false }).fill('new-user');
    await expect(dialog.getByRole('button', { name: 'Delete account' })).toBeDisabled();
    await dialog.getByLabel('Your administrator password').fill('fixture-admin-delete-password');
    await dialog.getByLabel('Your authenticator or recovery code').fill('123456');
    await dialog.getByRole('button', { name: 'Delete account' }).click();
    await expect(page.getByText('No accounts match your search.')).toBeVisible();
    expect(mutations).toBe(6);
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
  });
}

test('non-admin sees an explanation without requesting private user data', async ({ page }) => {
  let requests = 0;
  await page.route('**/api/v1/auth/me', (route) => route.fulfill({ json: { user: account(3, 'member') } }));
  await page.route('**/api/v1/admin/users**', async (route) => {
    requests++;
    await route.fulfill({ status: 403 });
  });
  await page.goto('/admin/users');
  await expect(page.getByRole('alert')).toHaveText('Only instance administrators can manage users.');
  await expect(page.getByRole('button', { name: 'Create user' })).toHaveCount(0);
  expect(requests).toBe(0);
});
