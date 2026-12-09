import { readFile } from 'node:fs/promises';
import { join } from 'node:path';
import { expect, test } from '@playwright/test';

const fixtures = process.env.SOURCELAB_TEST_UNREAL_FIXTURES;
const repo = '00000000-0000-4000-8000-000000000052';
const api = `**/api/v1/repos/${repo}`;
const pin = 'a'.repeat(64);
const origin = '/river/game';
const now = '2026-12-01T00:00:00Z';
const isolation = "default-src 'none'; script-src 'wasm-unsafe-eval'; connect-src 'none'; worker-src 'none'";

for (const sample of [
  { file: 'DT_MyTable1.uasset', width: 1440, theme: 'light', editor: 'Unreal Engine 5.4.4', name: '/Game/P1/Dialogs/DT_MyTable1', version: 1012 },
  { file: 'NewMap_UE51.umap', width: 390, theme: 'dark', editor: 'Unreal Engine 5.1.0', name: '/Game/NewMap', version: 1008 },
  { file: 'MEC_Visualization.uasset', width: 390, theme: 'light', editor: 'Unreal Engine 5.6.0', name: 'MEC_Visualization', version: 1017 },
  { file: 'DT_UE57.uasset', width: 1440, theme: 'dark', editor: 'Not recorded in this package', name: 'DT_UE57', version: 1018 },
  { file: 'BP_GRTManager.uasset', width: 390, theme: 'dark', editor: 'Unreal Engine 5.8.2', name: '/GRT/Blueprints/BP_GRTManager', version: 1018 },
  { file: 'BP_BrushBaker.uasset', width: 1440, theme: 'dark', editor: 'Unreal Engine 5.8.2', name: 'BP_BrushBaker', version: 1018 },
  { file: 'ABP_01_01_RootBone.uasset', width: 390, theme: 'light', editor: 'Unreal Engine 5.8.4', name: 'ABP_01_01_RootBone', version: 1018 },
  { file: 'WB_RadialSlider.uasset', width: 1440, theme: 'dark', editor: 'Unreal Engine 5.0.3', name: 'None', version: 1004 },
  { file: 'TackPlayer_HUD.uasset', width: 390, theme: 'light', editor: 'Unreal Engine 5.0.3', name: 'None', version: 1004 },
  { file: 'TackPlayer_HUD.uasset', width: 1440, theme: 'dark', editor: 'Unreal Engine 5.0.3', name: 'None', version: 1004 },
  { file: 'MS_VolumeNode_UE58.uasset', width: 390, theme: 'dark', editor: 'Unreal Engine 5.8.0', name: 'VolumeNode_MetaSound', version: 1018 },
  { file: 'NewWorld.umap', width: 1440, theme: 'light', editor: 'Unreal Engine 5.8.2', name: '/GRT/Maps/NewWorld', version: 1018 },
] as const) {
  test(`production surface: inspect real Unreal ${sample.file} only on demand at ${sample.width}px`, async ({ page }) => {
    test.skip(!fixtures, 'Download the pinned Unreal fixtures with scripts/fetch-unreal-metadata-fixtures.sh');
    if (!fixtures) return;
    const fixture = await readFile(join(fixtures, sample.file));
    const broken = 'Unsupported.uasset';
    await page.route('**/api/v1/**', (req) => req.fulfill({ status: 404, json: { error: 'Not available in this fixture' } }));
    await page.route('**/api/v1/auth/me', (req) => req.fulfill({ status: 401, json: { error: 'Not signed in' } }));
    await page.route('**/api/v1/instance', (req) => req.fulfill({ json: { name: 'SourceLab', default_repository_visibility: 'public', allow_public_registration: true } }));
    await page.route('**/api/v1/repos/by-path/river/game', (req) => req.fulfill({ json: {
      id: repo, project_id: '00000000-0000-4000-8000-000000000053', owner: 'river', slug: 'game',
      description: '', visibility: 'public', archived: false, issues_enabled: true, pulls_enabled: true,
      lore_remote_name: 'river/game', provisioning_state: 'active', lore_remote_url: null, created_at: now,
    } }));
    await page.route(`${api}/permissions`, (req) => req.fulfill({ json: { can_view: true, can_write: false, can_admin: false, can_create_issue: false, archived: false, issues_enabled: true, pulls_enabled: true } }));
    await page.route(`${api}/open-counts`, (req) => req.fulfill({ json: { open_issues: 0, open_pull_requests: 0 } }));
    await page.route(`${api}/history?*`, (req) => req.fulfill({ json: { entries: [], has_more: false, total: 0 } }));
    await page.route(`${api}/tree**`, (req) => req.fulfill({ json: {
      entries: [{ path: sample.file, kind: 'file' }, { path: broken, kind: 'file' }], revision: pin, verified_revision: pin,
    } }));
    await page.route(`${api}/file?*`, (req) => {
      const url = new URL(req.request().url());
      const path = url.searchParams.get('path') ?? '';
      expect(url.searchParams.get('revision')).toBe(pin);
      return req.fulfill({ json: { view: 'asset-metadata', path, size: fixture.byteLength, revision: pin, preview_plugin: 'unreal' } });
    });
    let enabled = true;
    await page.route('**/api/v1/preview-plugins', (req) => req.fulfill({ json: {
      plugins: ['raster', 'media', 'glb', 'unreal'].map((id) => ({ id, name: id, description: id, enabled: id === 'unreal' && enabled })),
    } }));
    const opened: string[] = [];
    await page.route('**/unreal-metadata-worker.js', async (req) => {
      opened.push('worker');
      const response = await req.fetch();
      await req.fulfill({ response, headers: { ...response.headers(), 'content-security-policy': isolation } });
    });
    await page.route('**/unreal-metadata.wasm', async (req) => {
      opened.push('wasm');
      await req.continue();
    });
    await page.route(`${api}/unreal-metadata-preview?*`, (req) => {
      const url = new URL(req.request().url());
      expect(url.searchParams.get('revision')).toBe(pin);
      const name = url.searchParams.get('path') ?? '';
      opened.push(name);
      // The unsupported fixture is a truncated package, not a synthetic decoder.
      return req.fulfill({ contentType: 'application/octet-stream', body: name === broken ? fixture.subarray(0, 8) : fixture });
    });
    await page.setViewportSize({ width: sample.width, height: 860 });
    await page.emulateMedia({ colorScheme: sample.theme });
    const graphSample = sample.file === 'BP_BrushBaker.uasset' || sample.file === 'ABP_01_01_RootBone.uasset' ||
      sample.file === 'WB_RadialSlider.uasset' || sample.file === 'MS_VolumeNode_UE58.uasset';
    if (graphSample) {
      await page.goto(`${origin}?${new URLSearchParams({ file: sample.file, revision: pin })}`);
    } else {
      await page.goto(origin);
      await page.getByRole('button', { name: sample.file, exact: true }).click();
    }
    await expect(page.getByRole('button', { name: 'Inspect Unreal package' })).toBeVisible();
    expect(opened).toEqual([]);
    await page.getByRole('button', { name: 'Inspect Unreal package' }).click();
    const panel = page.getByRole('region', { name: 'Unreal Engine Asset Inspector' });
    await expect(panel.getByText(sample.editor, { exact: true })).toBeVisible();
    await expect(panel.getByText(String(sample.version), { exact: true })).toBeVisible();
    await expect(panel.locator('dl').getByText(sample.name, { exact: false }).first()).toBeVisible();
    expect(opened).toEqual(expect.arrayContaining([sample.file, 'wasm', 'worker']));
    if (sample.file === 'TackPlayer_HUD.uasset') {
      const hierarchy = panel.getByRole('region', { name: 'UMG widget hierarchy' });
      await expect(hierarchy.getByText('UMG widget hierarchy (15)', { exact: true })).toBeVisible();
      const root = hierarchy.locator('details > ul > li');
      await expect(root).toHaveCount(1);
      await expect(root.getByText('CanvasPanel_33', { exact: true })).toBeVisible();
      const direct = root.locator(':scope > ul > li');
      await expect(direct).toHaveCount(2);
      await expect(direct.first().getByText('WB_RadialSlider', { exact: true })).toBeVisible();
      await expect(direct.last().getByText('HorizontalBox_0', { exact: true })).toBeVisible();
      const nested = direct.last().locator(':scope > ul > li');
      await expect(nested).toHaveCount(12);
      await expect(nested.first().getByText('WB_VolumeSlider_1', { exact: true })).toBeVisible();
      await expect(nested.first().getByText('Slot: HorizontalBoxSlot', { exact: true })).toBeVisible();
      await expect(hierarchy.getByText('Only part of the hierarchy', { exact: false })).toHaveCount(0);
    } else if (sample.file === 'WB_RadialSlider.uasset') {
      await expect(panel.getByRole('region', { name: 'UMG widget hierarchy' }).getByText('AudioVolumeRadialSlider_59', { exact: true })).toBeVisible();
    } else {
      await expect(panel.getByRole('region', { name: 'UMG widget hierarchy' })).toHaveCount(0);
    }
    if (sample.file === 'BP_GRTManager.uasset') {
      await panel.getByText('Recorded package dependencies', { exact: false }).click();
      await expect(panel.getByText('/Game/TerraDyne/Blueprints/BP_TerraDyneManager', { exact: true })).toBeVisible();
      await expect(panel.getByText('/Script/GRT', { exact: true })).toBeVisible();
    }
    if (graphSample) {
      const graph = panel.getByRole('region', { name: 'Unreal graph viewer' });
      await expect(graph).toBeVisible();
      const chooser = graph.getByLabel('Graph', { exact: true });
      if (sample.file !== 'MS_VolumeNode_UE58.uasset') {
        const option = chooser.getByRole('option', { name: sample.file === 'ABP_01_01_RootBone.uasset' ? /^AnimGraph\s+\(/ : /^EventGraph\s+\(/ });
        await expect(option).toHaveCount(1);
        await chooser.selectOption(await option.getAttribute('value') ?? '');
      }
      const wires = sample.file === 'BP_BrushBaker.uasset' ? 7 : sample.file === 'ABP_01_01_RootBone.uasset' ? 4 :
        sample.file === 'WB_RadialSlider.uasset' ? 2 : 5;
      await expect(graph.locator('path.wire')).toHaveCount(wires);
      if (sample.file === 'BP_BrushBaker.uasset') {
        const drawing = graph.locator('svg.graph');
        const node = drawing.locator('rect.card').first();
        const width = () => node.evaluate((card) => card.getBoundingClientRect().width);
        const fit = graph.getByRole('button', { name: 'Fit graph' });
        const viewBox = await drawing.getAttribute('viewBox');
        const originalWidth = await width();
        await graph.getByRole('button', { name: 'Zoom in' }).click();
        await expect.poll(width).toBeGreaterThan(originalWidth);
        await graph.getByRole('button', { name: 'Zoom out' }).click();
        await expect.poll(async () => Math.abs(await width() - originalWidth)).toBeLessThan(0.05);
        await graph.getByRole('button', { name: 'Pan left' }).click();
        await expect(drawing).not.toHaveAttribute('viewBox', viewBox ?? '');
        await expect.poll(async () => Math.abs(await width() - originalWidth)).toBeLessThan(0.05);
        await fit.click();
        await expect(drawing).toHaveAttribute('viewBox', viewBox ?? '');

        // Default ordinary scrolling survives over the SVG, and browser zoom
        // shortcuts outside it are not consumed by the graph.
        expect(await drawing.evaluate((svg) => svg.dispatchEvent(new WheelEvent('wheel',
          { bubbles: true, cancelable: true, deltaY: 120 })))).toBe(true);
        expect(await fit.evaluate((button) => button.dispatchEvent(new WheelEvent('wheel',
          { bubbles: true, cancelable: true, ctrlKey: true, deltaY: -120 })))).toBe(true);
        await expect(drawing).toHaveAttribute('viewBox', viewBox ?? '');
        await drawing.scrollIntoViewIfNeeded();
        const bounds = await drawing.boundingBox();
        if (!bounds) throw new Error('Blueprint SVG not visible');
        const point = { x: Math.round(bounds.x + bounds.width * 0.63), y: Math.round(bounds.y + bounds.height * 0.46) };
        const unitsAtPointer = () => drawing.evaluate((svg: SVGSVGElement, p) => {
          const matrix = svg.getScreenCTM()?.inverse();
          if (!matrix) throw new Error('Blueprint SVG has no screen transform');
          const coord = new DOMPoint(p.x, p.y).matrixTransform(matrix);
          return { x: coord.x, y: coord.y };
        }, point);
        const before = await unitsAtPointer();
        await page.mouse.move(point.x, point.y);
        await page.keyboard.down('Control');
        try {
          await page.mouse.wheel(0, -180);
          await expect.poll(width).toBeGreaterThan(originalWidth * 1.2);
        } finally {
          await page.keyboard.up('Control');
        }
        const after = await unitsAtPointer();
        expect(Math.hypot(before.x - after.x, before.y - after.y)).toBeLessThan(0.5);
        await fit.click();
        await expect(drawing).toHaveAttribute('viewBox', viewBox ?? '');
      }
    }
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
    await page.getByRole('link', { name: 'Back to directory' }).click();
    await page.getByRole('button', { name: broken, exact: true }).click();
    await page.getByRole('button', { name: 'Inspect Unreal package' }).click();
    await expect(page.getByText('Could not inspect this editor package.', { exact: false })).toBeVisible();
    await expect(page.getByRole('link', { name: 'Download original' })).toHaveAttribute('href',
      `/api/v1/repos/${repo}/raw?path=${broken}&revision=${pin}&download=1`);
    enabled = false;
    await page.reload();
    await expect(page.getByRole('link', { name: 'Download original' })).toBeVisible();
    await expect(page.getByRole('button', { name: 'Inspect Unreal package' })).toHaveCount(0);
  });
}
