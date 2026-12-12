import { expect, test } from '@playwright/test';

const repo = {
  id: '10000000-0000-4000-8000-000000000051', project_id: '10000000-0000-4000-8000-000000000050',
  owner: 'river', slug: 'renderer', description: '', visibility: 'private', archived: false,
  issues_enabled: true, pulls_enabled: true, provisioning_state: 'active',
  lore_remote_name: 'river/renderer', lore_remote_url: null, created_at: '2026-12-01T00:00:00Z',
};
const user = { id: '10000000-0000-4000-8000-000000000053', username: 'river', email: 'river@example.test' };

for (const { width, theme } of [{ width: 390, theme: 'dark' }, { width: 1440, theme: 'light' }] as const) {
  test(`production surface manages separate metadata tokens at ${width}px (${theme})`, async ({ page, context, baseURL }) => {
    if (!baseURL) throw Error('Preview URL is required');
    await page.setViewportSize({ width, height: 850 });
    await page.emulateMedia({ colorScheme: theme });
    await context.addCookies([{ name: 'versionlab_csrf', value: 'metadata-test', url: baseURL }]);
    await page.route('**/api/v1/auth/me', (route) => route.fulfill({ json: { user } }));
    await page.route('**/api/v1/instance', (route) => route.fulfill({ json: { name: 'VersionLab', allow_public_registration: true, default_repository_visibility: 'private' } }));
    await page.route('**/api/v1/repos/by-path/river/renderer', (route) => route.fulfill({ json: repo }));
    const path = `**/api/v1/repos/${repo.id}`;
    await page.route(`${path}/permissions`, (route) => route.fulfill({ json: {
      can_view: true, can_write: true, can_admin: true, can_create_issue: true,
      archived: false, issues_enabled: true, pulls_enabled: true,
    } }));
    await page.route(`${path}/open-counts`, (route) => route.fulfill({ json: { open_issues: 0, open_pull_requests: 0 } }));
    await page.route('**/api/v1/user/work/recent', (route) => route.fulfill({ status: 204 }));
    await page.route(`${path}/access-tokens`, (route) => route.fulfill({ json: {
      tokens: [], can_create: true, can_create_mirror_write: false,
    } }));
    const now = Math.trunc(Date.now() / 1000);
    const record = { id: '10000000-0000-4000-8000-000000000054', name: 'Inventory bot', scope: 'repository:metadata:read',
      created_at: now, expires_at: now + 86400 * 30, revoked_at: 0 };
    const secret = 'sl_repo_metadata_public-test-fixture-not-an-issued-token';
    let created = false;
    let loads = 0;
    await page.route(`${path}/metadata-tokens**`, (route) => {
      const req = route.request();
      if (req.method() === 'GET') {
        loads += 1;
        return route.fulfill({ json: { tokens: created ? [record] : [], can_create: true } });
      }
      expect(req.headers()['x-csrf-token']).toBe('metadata-test');
      if (req.method() === 'POST') {
        expect(req.postDataJSON()).toEqual({ name: record.name, expires_in_days: 30 });
        created = true;
        return route.fulfill({ status: 201, json: { ...record, token: secret } });
      }
      expect(req.url()).toContain(`/metadata-tokens/${record.id}`);
      record.revoked_at = now;
      return route.fulfill({ status: 204 });
    });
    await page.goto('/river/renderer/settings/access-tokens');
    await expect(page.getByRole('button', { name: 'Create read-only token' })).toBeVisible();
    expect(loads).toBe(0);
    const drawer = page.locator('details').filter({ hasText: 'Repository metadata API tokens' });
    await drawer.locator('summary').click();
    await expect(drawer.getByText('No metadata tokens yet.')).toBeVisible();
    await drawer.getByLabel('Metadata token name').fill(record.name);
    await drawer.getByRole('button', { name: 'Create metadata token' }).click();
    await expect(drawer.getByRole('textbox', { name: 'New metadata token' })).toHaveValue(secret);
    await drawer.locator('summary').click();
    await drawer.locator('summary').click();
    await expect(drawer.getByText(record.name)).toBeVisible();
    await expect(drawer.getByRole('textbox', { name: 'New metadata token' })).toHaveCount(0);
    await drawer.getByRole('button', { name: 'Revoke metadata token', exact: true }).click();
    await drawer.getByRole('button', { name: 'Confirm revoke metadata token' }).click();
    await expect(drawer.getByRole('list', { name: 'Metadata tokens' })).toContainText('Revoked');
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
  });
}
