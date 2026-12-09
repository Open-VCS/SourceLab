import { expect, test } from '@playwright/test';

const repo = '00000000-0000-4000-8000-000000000042';
const api = `**/api/v1/repos/${repo}`;
const pin = 'a'.repeat(64);
const rootPath = '/river/renderer';
const now = '2026-12-01T00:00:00Z';

test('production surface: pinned asset metadata waits for a preview click and preserves contents and download', async ({ page }) => {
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

  await page.route(`${api}/tree**`, (req) => req.fulfill({ json: {
    entries: [{ path: 'Diffuse.png', kind: 'file' }], revision: pin, verified_revision: pin,
  } }));
  const events: string[] = [];
  await page.route(`${api}/file?*`, (req) => {
    const url = new URL(req.request().url());
    const path = url.searchParams.get('path') ?? '';
    events.push(url.searchParams.get('view') ?? 'contents');
    expect(url.searchParams.get('revision')).toBe(pin);
    return req.fulfill({ json: url.searchParams.has('view')
      ? { view: 'asset-metadata', path, size: 62, revision: pin, preview_plugin: 'raster' }
      : { path, size: 10, revision: pin, is_binary: false, content: 'some source' },
    });
  });
  await page.route('**/api/v1/preview-plugins', (req) => req.fulfill({ json: {
    plugins: ['raster', 'media', 'glb', 'unreal'].map((id) => ({ id, name: id, description: id, enabled: id === 'raster' })),
  } }));
  await page.route(`${api}/raw?*`, (req) => {
    const url = new URL(req.request().url());
    expect(url.searchParams.get('revision')).toBe(pin);
    events.push(url.searchParams.get('preview') ?? 'raw');
    return req.fulfill({ status: 415 });
  });

  await page.setViewportSize({ width: 390, height: 850 });
  await page.goto(rootPath);
  await page.getByRole('button', { name: 'Diffuse.png' }).click();
  await expect(page.getByRole('heading', { name: 'Diffuse.png' })).toBeVisible();
  await expect(page.getByText('Diffuse.png · 62 bytes · aaaaaaaaaaaa')).toBeVisible();
  const location = new URL(page.url());
  expect(location.searchParams.get('revision')).toBe(pin);
  await expect(page.getByRole('link', { name: 'Raw', exact: true })).toHaveAttribute('href', `/api/v1/repos/${repo}/raw?path=Diffuse.png&revision=${pin}`);
  await expect(page.getByRole('link', { name: 'Download original', exact: true })).toHaveAttribute('href', `/api/v1/repos/${repo}/raw?path=Diffuse.png&revision=${pin}&download=1`);
  await expect(page.getByRole('img', { name: 'Preview of Diffuse.png' })).toHaveCount(0);
  expect(events).toEqual(['asset-metadata']);

  await page.getByRole('button', { name: 'Open image preview' }).click();
  await expect(page.getByText('This image could not be previewed.')).toBeVisible();
  expect(events).toEqual(['asset-metadata', 'image']);
  await page.getByRole('button', { name: 'Close image preview' }).click();
  await expect(page.getByRole('button', { name: 'Open image preview' })).toBeVisible();

  await page.getByRole('button', { name: 'View file contents' }).click();
  await expect(page.getByText('some source')).toBeVisible();
  expect(events).toEqual(['asset-metadata', 'image', 'contents']);

  await page.goto(`${rootPath}?file=Diffuse.png&revision=${pin}&line=1#L1`);
  await expect(page.getByText('some source')).toBeVisible();
  expect(events).toEqual(['asset-metadata', 'image', 'contents', 'contents']);
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
});
