import { expect, test } from '@playwright/test';

const repo = '00000000-0000-4000-8000-000000000042';
const api = `**/api/v1/repos/${repo}`;
const pin = 'a'.repeat(64);
const rootPath = '/river/renderer';
const now = '2026-12-01T00:00:00Z';

test('production surface: instance permissions control anonymous viewer surfaces without removing original downloads', async ({ page }) => {
  await page.route('**/api/v1/auth/me', (req) => req.fulfill({ status: 401, json: { error: 'Not signed in' } }));
  await page.route('**/api/v1/instance', (req) => req.fulfill({ json: { name: 'SourceLab', default_repository_visibility: 'public', allow_public_registration: true } }));
  await page.route('**/api/v1/repos/by-path/river/renderer', (req) => req.fulfill({ json: {
    id: repo, project_id: '00000000-0000-4000-8000-000000000043', owner: 'river', slug: 'renderer',
    description: '', visibility: 'public', archived: false, issues_enabled: true, pulls_enabled: true,
    lore_remote_name: 'river/renderer', provisioning_state: 'active', lore_remote_url: null, created_at: now,
  } }));
  await page.route(`${api}/permissions`, (req) => req.fulfill({ json: { can_view: true, can_write: false, can_admin: false, can_create_issue: false, archived: false, issues_enabled: true, pulls_enabled: true } }));
  await page.route(`${api}/open-counts`, (req) => req.fulfill({ json: { open_issues: 0, open_pull_requests: 0 } }));
  await page.route(`${api}/history?*`, (req) => req.fulfill({ json: { entries: [], has_more: false, total: 0 } }));
  await page.route(`${api}/tree?*`, (req) => req.fulfill({ json: { entries: [], revision: pin } }));
  await page.route(`${api}/file?*`, (req) => {
    const path = new URL(req.request().url()).searchParams.get('path') ?? '';
    return req.fulfill({ json: { path, content: '', is_binary: true, revision: pin, size: 64,
      mime: path.endsWith('.png') ? 'image/png' : 'application/octet-stream',
    } });
  });
  const enabled = new Set<string>();
  await page.route('**/api/v1/preview-plugins', (req) => req.fulfill({ json: {
    plugins: ['raster', 'media', 'glb'].map((id) => ({ id, name: id, description: id, enabled: enabled.has(id) })),
  } }));
  const rasterRequests: string[] = [];
  await page.route(`${api}/raw?*`, (req) => {
    rasterRequests.push(req.request().url());
    return req.fulfill({ status: 415 });
  });
  await page.setViewportSize({ width: 390, height: 844 });

  for (const [id, filename, label] of [
    ['raster', 'Diffuse.png', 'Preview of Diffuse.png'],
    ['media', 'clip.wav', 'Open audio preview'],
    ['glb', 'geometry.glb', 'Open 3D preview'],
  ] as const) {
    const route = `${rootPath}?file=${filename}&revision=${pin}`;
    const control = () => id === 'raster' ? page.getByRole('img', { name: label }) : page.getByRole('button', { name: label });
    await page.goto(route);
    const download = page.getByRole('link', { name: 'Download original' });
    await expect(download).toHaveAttribute('href', /download=1$/);
    await expect(control()).toHaveCount(0);
    enabled.add(id);
    await page.evaluate(() => document.dispatchEvent(new Event('visibilitychange')));
    await expect(control()).toBeVisible();
    if (id === 'glb') {
      await page.route('**/api/v1/repos/*/glb-preview?*', (req) => req.fulfill({ status: 503 }));
      await control().click();
      await expect(page.getByText('This pinned geometry is unavailable.')).toBeVisible();
    }
    enabled.delete(id);
    const refresh = page.waitForResponse('**/api/v1/preview-plugins');
    await page.evaluate(() => document.dispatchEvent(new Event('visibilitychange')));
    await refresh;
    await expect(control()).toHaveCount(0);
    await expect(download).toHaveAttribute('href', /download=1$/);
  }
  expect(rasterRequests.map((request) => new URL(request).searchParams.get('preview'))).toEqual(['image']);
});
