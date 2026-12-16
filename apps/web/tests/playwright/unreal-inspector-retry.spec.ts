import { expect, type Page, test } from './fixture';

const repo = '00000000-0000-4000-8000-000000000052';
const api = `**/api/v1/repos/${repo}`;
const pin = 'a'.repeat(64);
const origin = '/river/game';
const now = '2026-12-01T00:00:00Z';
const file = 'BP_AssetInspectorFixture.uasset';
const graphName = 'RebuildVolumeMaterialOverridesAfterSelectionAndValidatePipelinePins';
const shared = {
  savedBy: '5.8.4', packageName: `/Game/Sample/${'w'.repeat(96)}`, objectVersion: 1018,
  nameCount: 10, importCount: 0, exportCount: 2, imports: [], exports: [],
  dependencies: { complete: true, entries: [] }, properties: { complete: true, entries: [] },
};
const output = { id: 'output_pin', name: 'Result', direction: 'output', type: 'Float', defaultValue: null };
const input = { id: 'input_pin', name: 'InputWeight', direction: 'input', type: 'Float', defaultValue: '1.0' };
const graphFixture = {
  ...shared, graphs: { complete: true, entries: [{
    id: 'Graph', name: graphName, kind: 'Blueprint', nodes: [
      { id: 'input', title: 'Read current override', kind: 'Function', x: 0, y: 0, pins: [output] },
      { id: 'output', title: 'Update material override', kind: 'Function', x: 460, y: 160, pins: [input] },
    ], edges: [{ sourceNode: 'input', sourcePin: output.id, targetNode: 'output', targetPin: input.id }],
  }] },
};
async function repoFixture(page: Page) {
  await page.route('**/api/v1/auth/me', (r) => r.fulfill({ status: 401, json: { error: 'Not signed in' } }));
  await page.route('**/api/v1/instance', (r) => r.fulfill({ json: { name: 'SourceLab', default_repository_visibility: 'public' } }));
  await page.route('**/api/v1/repos/by-path/river/game', (r) => r.fulfill({ json: {
    id: repo, project_id: '00000000-0000-4000-8000-000000000053', owner: 'river', slug: 'game',
    description: '', visibility: 'public', archived: false, issues_enabled: true, pulls_enabled: true,
    lore_remote_name: 'river/game', provisioning_state: 'active', lore_remote_url: null, created_at: now,
  } }));
  await page.route(`${api}/permissions`, (r) => r.fulfill({ json: { can_view: true, can_write: false, can_admin: false, can_create_issue: false, archived: false, issues_enabled: true, pulls_enabled: true } }));
  await page.route(`${api}/open-counts`, (r) => r.fulfill({ json: { open_issues: 0, open_pull_requests: 0 } }));
  await page.route(`${api}/history?*`, (r) => r.fulfill({ json: { entries: [], has_more: false, total: 0 } }));
  await page.route(`${api}/tree**`, (r) => r.fulfill({ json: { entries: [{ path: file, kind: 'file' }], revision: pin, verified_revision: pin } }));
  await page.route(`${api}/file?*`, (r) => {
    const url = new URL(r.request().url());
    expect(url.searchParams.get('revision')).toBe(pin);
    return r.fulfill({ json: { view: 'asset-metadata', path: url.searchParams.get('path') ?? '', size: 1024, revision: pin, preview_plugin: 'unreal' } });
  });
  await page.route('**/api/v1/preview-plugins', (r) => r.fulfill({ json: {
    plugins: ['raster', 'media', 'glb', 'unreal'].map((id) => ({ id, name: id, description: id, enabled: id === 'unreal' })),
  } }));
  await page.route('**/unreal-metadata.wasm', (r) => r.fulfill({ contentType: 'application/wasm', body: Buffer.from([0, 97, 115, 109, 1, 0, 0, 0]) }));
}

// A fixture worker supplies already-decoded metadata; these are inspector UI tests, not parser tests.
for (const width of [320, 1440]) {
  test(`production surface: Unreal inspection retries retain keyboard focus at ${width}px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 850 });
    await page.emulateMedia({ colorScheme: width === 320 ? 'dark' : 'light' });
    await repoFixture(page);
    await page.route('**/unreal-metadata-worker.js', (route) => route.fulfill({
      contentType: 'text/javascript', body: `onmessage = () => postMessage(${JSON.stringify({ ok: true, value: graphFixture })});`,
    }));
    const gates = [Promise.withResolvers<void>(), Promise.withResolvers<void>(), Promise.withResolvers<void>()] as const;
    let attempts = 0;
    await page.route(`${api}/unreal-metadata-preview?*`, async (route) => {
      const index = attempts++;
      const gate = gates[index];
      if (!gate) throw new Error('Unexpected duplicate inspection request');
      const url = new URL(route.request().url());
      expect(url.searchParams.get('revision')).toBe(pin);
      expect(url.searchParams.get('path')).toBe(file);
      await gate.promise;
      if (index < 2) return route.fulfill({ status: 503, json: { error: 'Asset service is temporarily unavailable' } });
      return route.fulfill({ contentType: 'application/octet-stream', body: Buffer.from([1]) });
    });
    await page.goto(`${origin}?${new URLSearchParams({ file, revision: pin })}`);
    const panel = page.getByRole('region', { name: 'Unreal Engine Asset Inspector' });
    const loading = panel.getByRole('status').filter({ hasText: 'Inspecting pinned Unreal package…' });
    const download = page.getByRole('link', { name: 'Download original', exact: true });
    const downloadHref = `/api/v1/repos/${repo}/raw?path=${file}&revision=${pin}&download=1`;
    try {
      await expect(loading).toBeVisible();
      await expect(download).toHaveAttribute('href', downloadHref);
    } finally {
      gates[0].resolve();
    }

    const retry = panel.getByRole('button', { name: 'Retry inspection', exact: true });
    const retrying = panel.getByRole('button', { name: 'Retrying inspection…', exact: true });
    const failure = panel.getByRole('status').filter({ hasText: 'Could not inspect this editor package.' });
    await expect(failure).toBeVisible();
    await retry.press('Enter');
    try {
      await expect(loading).toBeVisible();
      await expect(retrying).toBeFocused();
      await expect(retrying).toBeDisabled();
      await expect(failure).toHaveCount(0);
      await page.keyboard.press('Enter');
      await expect(download).toHaveAttribute('href', downloadHref);
    } finally {
      gates[1].resolve();
    }
    await expect(failure).toBeVisible();
    await expect(retry).toBeFocused();

    await page.keyboard.press('Enter');
    try {
      await expect(loading).toBeVisible();
      await expect(retrying).toBeFocused();
      if (width === 1440) await download.focus();
    } finally {
      gates[2].resolve();
    }
    const heading = panel.getByRole('heading', { name: 'Unreal Engine Asset Inspector', exact: true });
    await expect(heading).toBeVisible();
    await expect(width === 320 ? heading : download).toBeFocused();
    await expect(retry).toHaveCount(0);
    await expect(failure).toHaveCount(0);
    await expect(download).toHaveAttribute('href', downloadHref);

    const graph = panel.getByRole('region', { name: 'Unreal graph viewer' });
    const drawing = graph.locator('svg');
    await expect(drawing.locator('path.wire')).toHaveCount(1);
    const before = await drawing.getAttribute('viewBox');
    await graph.getByRole('button', { name: 'Zoom in' }).press('Enter');
    await expect(drawing).not.toHaveAttribute('viewBox', before ?? '');
    await graph.getByRole('button', { name: 'Fit graph' }).press('Space');
    await expect(drawing).toHaveAttribute('viewBox', before ?? '');
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
    expect(attempts).toBe(3);
  });
}
