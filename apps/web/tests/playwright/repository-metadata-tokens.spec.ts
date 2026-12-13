import { expect, test } from '@playwright/test';

const repo = {
  id: '10000000-0000-4000-8000-000000000051', project_id: '10000000-0000-4000-8000-000000000050',
  owner: 'river', slug: 'renderer', description: '', visibility: 'private', archived: false,
  issues_enabled: true, pulls_enabled: true, provisioning_state: 'active',
  lore_remote_name: 'river/renderer', lore_remote_url: null, created_at: '2026-12-01T00:00:00Z',
};
const user = { id: '10000000-0000-4000-8000-000000000053', username: 'river', email: 'river@example.test' };

for (const { width, theme } of [{ width: 390, theme: 'dark' }, { width: 1440, theme: 'light' }] as const) {
  test(`production surface manages separate metadata and registry credentials at ${width}px (${theme})`, async ({ page, context, baseURL }) => {
    if (!baseURL) throw Error('Preview URL is required');
    await page.setViewportSize({ width, height: 850 });
    await page.emulateMedia({ colorScheme: theme });
    await context.addCookies([{ name: 'sourcelab_csrf', value: 'metadata-test', url: baseURL }]);
    await page.route('**/api/v1/auth/me', (route) => route.fulfill({ json: { user } }));
    await page.route('**/api/v1/instance', (route) => route.fulfill({ json: { name: 'SourceLab', allow_public_registration: true, default_repository_visibility: 'private' } }));
    await page.route('**/api/v1/repos/by-path/river/renderer', (route) => route.fulfill({ json: repo }));
    const path = `**/api/v1/repos/${repo.id}`;
    await page.route(`${path}/permissions`, (route) => route.fulfill({ json: {
      can_view: true, can_write: true, can_admin: true, can_create_issue: true,
      archived: false, issues_enabled: true, pulls_enabled: true,
    } }));
    await page.route(`${path}/open-counts`, (route) => route.fulfill({ json: { open_issues: 0, open_pull_requests: 0 } }));
    await page.route('**/api/v1/user/work/recent', (route) => route.fulfill({ status: 204 }));
    await page.route(`${path}/access-tokens`, (route) => route.fulfill({ json: {
      tokens: [], can_create: true, can_create_mirror_write: false, registry_available: true,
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
    const registrySecret = 'slreg_public-test-fixture-not-an-issued-token';
    const registryCredential = {
      id: '10000000-0000-4000-8000-000000000055', name: 'Registry build', may_push: true,
      created_at: new Date(now * 1000).toISOString(), expires_at: new Date((now + 7 * 86400) * 1000).toISOString(), revoked_at: null as string | null,
    };
    let registryCreated = false;
    await page.route(`${path}/registry-credentials**`, (route) => {
      const req = route.request();
      if (req.method() === 'GET') {
        return route.fulfill({ json: {
          items: registryCreated ? [registryCredential] : [], next_offset: null,
          origin: 'https://registry.example.test:5443', namespace: `r/${repo.id}/`, max_expiry_days: 30, can_push: true,
        } });
      }
      expect(req.headers()['x-csrf-token']).toBe('metadata-test');
      if (req.method() === 'POST') {
        expect(req.postDataJSON()).toEqual({ name: registryCredential.name, expires_in_days: 7, may_push: true });
        registryCreated = true;
        return route.fulfill({ status: 201, json: { ...registryCredential, secret: registrySecret } });
      }
      expect(req.url()).toContain(`/registry-credentials/${registryCredential.id}`);
      registryCredential.revoked_at = new Date(now * 1000).toISOString();
      return route.fulfill({ status: 204 });
    });
    const indexDigest = `sha256:${'8'.repeat(64)}`;
    await page.route(`${path}/registry-manifest?*`, (route) => {
      const req = route.request();
      const params = new URL(req.url()).searchParams;
      expect(req.method()).toBe('GET');
      expect(params.get('image')).toBe('build/tools');
      expect(req.headers().authorization).toBeUndefined();
      if (params.get('reference') === 'absent') {
        return route.fulfill({ status: 404, json: { error: { message: 'Image reference not found.' } } });
      }
      expect(params.get('reference')).toBe('latest');
      return route.fulfill({ json: { digest: indexDigest, media_type: 'application/vnd.oci.image.index.v1+json', size: 416 } });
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
    const inspector = page.getByRole('region', { name: 'Inspect a container image' });
    await inspector.getByLabel('Image name').fill('build/tools');
    await inspector.getByLabel('Tag or manifest digest').fill('latest');
    await inspector.getByRole('button', { name: 'Inspect image' }).click();
    const manifest = inspector.getByRole('region', { name: 'Manifest metadata' });
    await expect(manifest).toContainText(indexDigest);
    await expect(manifest).toContainText('416 B');
    await inspector.getByLabel('Tag or manifest digest').fill('absent');
    await inspector.getByRole('button', { name: 'Inspect image' }).click();
    await expect(manifest).toHaveCount(0);
    await expect(inspector.getByRole('alert')).toBeVisible();
    const registry = page.getByRole('region', { name: 'Container registry credentials' });
    await expect(registry.getByText(`registry.example.test:5443/r/${repo.id}/<image>`, { exact: true })).toBeVisible();
    await registry.getByLabel('Registry credential name').fill(registryCredential.name);
    await registry.getByLabel('Registry access').selectOption({ label: 'Pull and push' });
    await registry.getByRole('button', { name: 'Create registry credential' }).click();
    await expect(registry.getByRole('textbox', { name: 'Registry secret' })).toHaveValue(registrySecret);
    await expect(registry.getByText(`docker login registry.example.test:5443 --username ${registryCredential.id}`, { exact: true })).toBeVisible();
    await registry.getByRole('button', { name: 'Hide registry secret' }).click();
    await expect(registry.getByRole('textbox', { name: 'Registry secret' })).toHaveCount(0);
    await registry.getByRole('button', { name: 'Revoke registry credential' }).click();
    await registry.getByRole('button', { name: 'Confirm revoke' }).click();
    await expect(registry.getByRole('list', { name: 'Registry credentials' })).toContainText('Revoked');
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
  });
}
