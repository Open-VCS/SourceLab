import { expect, test } from '@playwright/test';

const repo = {
  id: '00000000-0000-4000-8000-000000000051', project_id: '00000000-0000-4000-8000-000000000050',
  owner: 'river', slug: 'renderer', description: '', visibility: 'private', archived: false,
  issues_enabled: true, pulls_enabled: true, provisioning_state: 'active',
  lore_remote_name: 'river/renderer', lore_remote_url: 'lore://example.test/river/renderer', created_at: '2026-12-01T00:00:00Z',
};
const user = { id: '00000000-0000-4000-8000-000000000053', username: 'river', email: 'river@example.test' };

for (const { width, theme } of [{ width: 390, theme: 'dark' }, { width: 1440, theme: 'light' }] as const) {
  test(`production surface manages CI service identities at ${width}px (${theme})`, async ({ page, context, baseURL }) => {
    if (!baseURL) throw Error('Preview URL is required');
    await page.setViewportSize({ width, height: 860 });
    await page.emulateMedia({ colorScheme: theme });
    await context.addCookies([{ name: 'versionlab_csrf', value: 'ci-identity-browser-fixture', url: baseURL }]);
    const api = `**/api/v1/repos/${repo.id}`;
    await page.route('**/api/v1/auth/me', (route) => route.fulfill({ json: { user } }));
    await page.route('**/api/v1/instance', (route) => route.fulfill({ json: {
      name: 'VersionLab', allow_public_registration: true, default_repository_visibility: 'private',
    } }));
    await page.route('**/api/v1/repos/by-path/river/renderer', (route) => route.fulfill({ json: repo }));
    await page.route(`${api}/settings*`, (route) => route.fulfill({ json: {
      repository: repo, owner: user, collaborators: [], default_branch_supported: false,
      storage: { storage_bytes: 0, revision_count: 0, latest_revision: '', stats_available: false },
    } }));
    await page.route(`${api}/permissions`, (route) => route.fulfill({ json: {
      can_view: true, can_write: true, can_admin: true, can_create_issue: true,
      archived: false, issues_enabled: true, pulls_enabled: true,
    } }));
    await page.route(`${api}/open-counts`, (route) => route.fulfill({ json: { open_issues: 0, open_pull_requests: 0 } }));
    await page.route('**/api/v1/user/work/recent', (route) => route.fulfill({ status: 204 }));

    const createdAt = 1800000000;
    const bot = { id: '00000000-0000-4000-8000-000000000054', name: 'studio-ci', created_at: createdAt, disabled_at: 0 };
    const key = { id: '00000000-0000-4000-8000-000000000055', context: 'ci/build', service_identity_id: bot.id,
      created_at: createdAt, expires_at: createdAt + 86400 };
    const token = `sl_status_${key.id}.fixture`;
    let exists = false;
    let activeCredential = false;
    await page.route(`${api}/revision-status-identities**`, (route) => {
      const req = route.request();
      if (req.method() === 'GET') return route.fulfill({ json: exists ? [bot] : [] });
      expect(req.headers()['x-csrf-token']).toBe('ci-identity-browser-fixture');
      if (new URL(req.url()).pathname.endsWith(`/${bot.id}/disable`)) {
        bot.disabled_at = createdAt + 100;
        activeCredential = false;
        return route.fulfill({ status: 204 });
      }
      expect(req.postDataJSON()).toEqual({ name: bot.name });
      exists = true;
      return route.fulfill({ status: 201, json: bot });
    });
    await page.route(`${api}/revision-status-credentials`, (route) => {
      const req = route.request();
      if (req.method() === 'GET') return route.fulfill({ json: activeCredential ? [key] : [] });
      expect(req.headers()['x-csrf-token']).toBe('ci-identity-browser-fixture');
      expect(req.postDataJSON()).toEqual({ context: key.context, expires_in_days: 30, service_identity_id: bot.id });
      activeCredential = true;
      return route.fulfill({ status: 201, json: { ...key, token } });
    });

    await page.goto('/river/renderer/settings/revision-status');
    const identities = page.getByRole('region', { name: 'CI service identities' });
    await expect(identities.getByText('No CI service identities yet.')).toBeVisible();
    await identities.getByLabel('Identity name').fill(bot.name);
    await identities.getByRole('button', { name: 'Create CI service identity' }).click();
    await expect(page.getByLabel('Report as')).toHaveValue(bot.id);
    await page.getByLabel('Check context').fill(key.context);
    await page.getByRole('button', { name: 'Create credential' }).click();
    await expect(page.getByRole('region', { name: 'One-time status credential' })).toContainText(token);
    await expect(page.getByText('CI service identity: studio-ci')).toBeVisible();

    await identities.getByRole('button', { name: 'Disable studio-ci' }).click();
    await identities.getByRole('button', { name: 'Cancel' }).click();
    await expect(identities.getByRole('button', { name: 'Disable studio-ci' })).toBeVisible();
    await identities.getByRole('button', { name: 'Disable studio-ci' }).click();
    await identities.getByRole('button', { name: 'Confirm disable' }).click();
    await expect(identities.getByText('Disabled', { exact: true })).toBeVisible();
    await expect(page.getByText(token)).toHaveCount(0);
    await expect(page.getByText('No active status-report credentials.')).toBeVisible();
    await page.reload();
    await expect(identities.getByText('Disabled', { exact: true })).toBeVisible();
    await expect(page.getByLabel('Report as').getByRole('option')).toHaveCount(1);
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
  });
}
