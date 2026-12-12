import { expect, test } from '@playwright/test';

const repo = '00000000-0000-4000-8000-000000000042';
const api = `**/api/v1/repos/${repo}`;
const pin = 'a'.repeat(64);
const rootPath = '/river/renderer';
const now = '2026-12-01T00:00:00Z';
const png = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+jQI0AAAAASUVORK5CYII=', 'base64');

function pcmWav() {
  const wav = Buffer.alloc(44 + 1600);
  wav.write('RIFF');
  wav.writeUInt32LE(wav.length - 8, 4);
  wav.write('WAVEfmt ', 8);
  wav.writeUInt32LE(16, 16);
  wav.writeUInt16LE(1, 20);
  wav.writeUInt16LE(1, 22);
  wav.writeUInt32LE(8000, 24);
  wav.writeUInt32LE(16000, 28);
  wav.writeUInt16LE(2, 32);
  wav.writeUInt16LE(16, 34);
  wav.write('data', 36);
  wav.writeUInt32LE(1600, 40);
  return wav;
}

test('production surface: instance permissions control anonymous viewer surfaces without removing original downloads', async ({ page }) => {
  // The fixture controls returns to the tab explicitly. Real visibility
  // transitions can also occur when the Chromium runner switches contexts.
  await page.addInitScript(() => {
    document.addEventListener('visibilitychange', (event) => {
      if (event.isTrusted) event.stopImmediatePropagation();
    }, { capture: true });
  });
  await page.route('**/api/v1/auth/me', (req) => req.fulfill({ status: 401, json: { error: 'Not signed in' } }));
  await page.route('**/api/v1/instance', (req) => req.fulfill({ json: { name: 'VersionLab', default_repository_visibility: 'public', allow_public_registration: true } }));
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
      mime: path.endsWith('.png') ? 'image/png' : path.endsWith('.wav') ? 'audio/wav' : 'application/octet-stream',
    } });
  });
  const enabled = new Set<string>();
  let catalogRequests = 0;
  let delayNextCatalog: (() => Promise<void>) | undefined;
  await page.route('**/api/v1/preview-plugins', async (req) => {
    catalogRequests++;
    const plugins = ['raster', 'media', 'glb', 'unreal'].map((id) => ({ id, name: id, description: id, enabled: enabled.has(id) }));
    const hold = delayNextCatalog;
    delayNextCatalog = undefined;
    if (!hold) return req.fulfill({ json: { plugins } });
    await hold();
    // A newer return can abort the held request before it sends its old state.
    await req.fulfill({ json: { plugins } }).catch(() => undefined);
  });
  const rasterRequests: string[] = [];
  await page.route(`${api}/raw?*`, (req) => {
    const url = new URL(req.request().url());
    rasterRequests.push(url.href);
    expect(url.searchParams.get('revision')).toBe(pin);
    expect(url.searchParams.get('preview')).toBe('image');
    return req.fulfill({ contentType: 'image/png', body: png });
  });
  await page.route(`${api}/media-preview?*`, (req) => {
    const url = new URL(req.request().url());
    expect(url.searchParams.get('revision')).toBe(pin);
    expect(url.searchParams.get('path')).toBe('clip.wav');
    return req.fulfill({ contentType: 'audio/wav', body: pcmWav() });
  });
  await page.setViewportSize({ width: 390, height: 844 });

  for (const [id, filename, label] of [
    ['raster', 'Diffuse.png', 'Preview of Diffuse.png'],
    ['media', 'clip.wav', 'Open audio preview'],
    ['glb', 'geometry.glb', 'Open 3D preview'],
  ] as const) {
    const route = `${rootPath}?file=${filename}&revision=${pin}`;
    const control = () => id === 'raster' ? page.getByRole('img', { name: label }) : page.getByRole('button', { name: label });
    const beforeNavigation = catalogRequests;
    const initialRefresh = page.waitForResponse('**/api/v1/preview-plugins');
    await page.goto(route);
    await initialRefresh;
    const download = page.getByRole('link', { name: 'Download original' });
    await expect(download).toHaveAttribute('href', /download=1$/);
    await expect(control()).toHaveCount(0);
    expect(catalogRequests - beforeNavigation).toBe(1);
    enabled.add(id);
    await page.evaluate(() => document.dispatchEvent(new Event('visibilitychange')));
    await expect(control()).toBeVisible();
    if (id === 'raster') {
      await expect.poll(() => control().evaluate((node) => node instanceof HTMLImageElement && node.naturalWidth)).toBe(1);
    } else if (id === 'media') {
      await control().click();
      const audio = page.locator('audio');
      await expect.poll(() => audio.evaluate((node) => node instanceof HTMLMediaElement && node.paused && node.duration)).toBe(0.1);
    } else if (id === 'glb') {
      await page.route('**/api/v1/repos/*/glb-preview?*', (req) => req.fulfill({ status: 503 }));
      await control().click();
      await expect(page.getByText('This pinned geometry is unavailable.')).toBeVisible();
    }
    enabled.delete(id);
    const refresh = page.waitForResponse('**/api/v1/preview-plugins');
    await page.evaluate(() => document.dispatchEvent(new Event('visibilitychange')));
    await refresh;
    await expect(control()).toHaveCount(0);
    if (id === 'media') await expect(page.locator('audio')).toHaveCount(0);
    await expect(download).toHaveAttribute('href', /download=1$/);
    expect(catalogRequests - beforeNavigation).toBe(3);
  }
  // Exercise the client-side navigation hook as well as initial hydration.
  const beforeClientNavigation = catalogRequests;
  const next = `${rootPath}?file=next.wav&revision=${pin}`;
  const clientRefresh = page.waitForResponse('**/api/v1/preview-plugins');
  await page.evaluate((href) => {
    document.documentElement.dataset.catalogFixtureDocument = 'retained';
    const link = document.createElement('a');
    link.href = href;
    document.body.append(link);
    link.click();
    link.remove();
  }, next);
  await clientRefresh;
  await expect(page).toHaveURL(/file=next\.wav/);
  await expect(page.getByRole('link', { name: 'Download original' })).toHaveAttribute('href', /path=next\.wav/);
  await expect(page.locator('html')).toHaveAttribute('data-catalog-fixture-document', 'retained');
  expect(catalogRequests - beforeClientNavigation).toBe(1);

  // Another tab can save policy while this tab's previous catalog read is
  // pending. Returning must use fresh state even if the older read succeeds.
  await page.bringToFront();
  const startedStale = Promise.withResolvers<void>();
  const releaseStale = Promise.withResolvers<void>();
  delayNextCatalog = () => {
    startedStale.resolve();
    return releaseStale.promise;
  };
  const beforeReturns = catalogRequests;
  enabled.add('media');
  await page.evaluate(() => document.dispatchEvent(new Event('visibilitychange')));
  await startedStale.promise;
  enabled.delete('media');
  try {
    const currentRefresh = page.waitForResponse('**/api/v1/preview-plugins');
    await page.evaluate(() => document.dispatchEvent(new Event('visibilitychange')));
    await currentRefresh;
    expect(catalogRequests - beforeReturns).toBe(2);
    await expect(page.getByRole('button', { name: 'Open audio preview' })).toHaveCount(0);
  } finally {
    releaseStale.resolve();
  }

  expect(rasterRequests.map((request) => new URL(request).searchParams.get('preview'))).toEqual(['image']);
});
