import { readFile } from 'node:fs/promises';
import { join } from 'node:path';
import { expect, test } from '@playwright/test';

const repo = '00000000-0000-4000-8000-000000000042';
const pull = '00000000-0000-4000-8000-000000000043';
const actor = '00000000-0000-4000-8000-000000000044';
const project = '00000000-0000-4000-8000-000000000045';
const base = 'a'.repeat(64);
const head = 'b'.repeat(64);
const asset = 'Content/Config.uasset';
const previous = 'Content/Old Config.uasset';
const fixtures = process.env.SOURCELAB_TEST_UNREAL_FIXTURES;
const api = `**/api/v1/repos/${repo}`;
const work = `**/api/v1/user/work/pulls/${pull}`;
const now = '2026-12-01T00:00:00Z';

for (const [width, scheme, route] of [
  [390, 'dark', `/dashboard/pulls/${pull}`],
  [1440, 'light', '/river/renderer/compare'],
] as const) {
  test(`production surface compares pinned Unreal dependencies at ${width}px`, async ({ page }) => {
    test.skip(!fixtures, 'Requires the pinned Unreal editor fixtures');
    if (!fixtures) return;
    const [before, after, blueprint, earlierBlueprint, oldGraph, newGraph, oldMaterial, newMaterial, materialGraph, oldSound, newSound] = await Promise.all([
      readFile(join(fixtures, 'DT_MyTable1.uasset')),
      readFile(join(fixtures, 'BP_GRTManager.uasset')),
      readFile(join(fixtures, 'BP_BrushBaker.uasset')),
      readFile(join(fixtures, 'BP_BrushBaker_Before.uasset')),
      readFile(join(fixtures, 'BP_BenchMarkSwapper_Before.uasset')),
      readFile(join(fixtures, 'BP_BenchMarkSwapper.uasset')),
      readFile(join(fixtures, 'MI_GRT_MWAM_DesertExample.uasset')),
      readFile(join(fixtures, 'MI_GRT_MWAM_IslandExample.uasset')),
      readFile(join(fixtures, 'M_GRT_ImportedModel.uasset')),
      readFile(join(fixtures, 'MS_HelloWorld_Before.uasset')),
      readFile(join(fixtures, 'MS_HelloWorld_After.uasset')),
    ]);
    await page.setViewportSize({ width, height: 880 });
    await page.emulateMedia({ colorScheme: scheme });
    let unrealEnabled = true;
    await page.route('**/api/v1/preview-plugins', (req) => req.fulfill({ json: {
      plugins: ['raster', 'media', 'glb', 'unreal'].map((id) => ({ id, name: id, description: id, enabled: id === 'unreal' && unrealEnabled })),
    } }));
    await page.route('**/api/v1/auth/me', (req) => req.fulfill({ json: { user: { id: actor, username: 'river', email: 'river@example.test' } } }));
    await page.route('**/api/v1/instance', (req) => req.fulfill({ json: { name: 'SourceLab', default_repository_visibility: 'private', allow_public_registration: true } }));
    await page.route('**/api/v1/user/work/**', (req) => req.fulfill({ json: { items: [], counts: {}, total: 0, next_offset: null, saved: false } }));
    await page.route(work, (req) => req.fulfill({ json: {
      id: pull, kind: 'pull', state: 'open', title: 'Review renderer textures', description: '',
      repository: 'river/renderer', repository_id: repo, repository_href: '/river/renderer',
      href: `/dashboard/pulls/${pull}`, occurred_at: now, source_branch: 'texturing', target_branch: 'main',
      can_manage_people: false, assignees: [], reviewers: [], base_revision: base, head_revision: head,
    } }));
    await page.route(`${work}/discussion?*`, (req) => req.fulfill({ json: {
      can_comment: true, can_review: false, items: [], next_offset: null, summary: { approved: 0, changes_requested: 0 },
    } }));
    await page.route(`${work}/review-threads?*`, (req) => req.fulfill({ json: { items: [], next_offset: null, can_comment: true } }));
    await page.route(`${work}/reviewed-files?*`, (req) => req.fulfill({ json: { reviewed: [], can_mark: true } }));
    await page.route('**/api/v1/repos/by-path/river/renderer', (req) => req.fulfill({ json: {
      id: repo, project_id: project, owner: 'river', slug: 'renderer', description: '', visibility: 'private',
      archived: false, issues_enabled: true, pulls_enabled: true, provisioning_state: 'active',
      lore_remote_name: 'river/renderer', lore_remote_url: null, created_at: now,
    } }));
    await page.route(`${api}/permissions`, (req) => req.fulfill({ json: {
      can_view: true, can_write: true, can_admin: true, can_create_issue: true, archived: false, issues_enabled: true, pulls_enabled: true,
    } }));
    await page.route(`${api}/open-counts`, (req) => req.fulfill({ json: { open_issues: 0, open_pull_requests: 0 } }));
    await page.route(`${api}/history?*`, (req) => req.fulfill({ json: {
      entries: [{ revision: head, summary: 'New texture' }, { revision: base, summary: 'Old texture' }],
      has_more: false, total: 2,
    } }));
    await page.route(`${api}/compare?*`, (req) => req.fulfill({ json: {
      repository_id: repo, base, head, files_changed: 1, additions: 0, deletions: 0,
      files: [
        { path: asset, previous_path: previous, action: 'move', patch: 'Binary files differ', binary: true, additions: 0, deletions: 0 },
      ],
    } }));
    const fetched: string[] = [];
    let denyHead = true;
    let payload = { old: before, next: after };
    await page.route(`${api}/unreal-metadata-preview?*`, (request) => {
      const query = new URL(request.request().url()).searchParams;
      const pin = query.get('revision');
      const path = query.get('path');
      expect([base, head]).toContain(pin);
      expect(path).toBe(pin === base ? previous : asset);
      fetched.push(`${pin}:${path}`);
      return pin === head && denyHead
        ? request.fulfill({ status: 403 })
        : request.fulfill({ contentType: 'application/octet-stream', body: pin === base ? payload.old : payload.next });
    });
    await page.route(`${api}/revision-statuses?*`, (req) => req.fulfill({ json: { revision: head, items: [] } }));
    const diffFragment = width < 500 ? `#${encodeURIComponent(`review-file-${encodeURIComponent(asset)}`)}` : '';
    await page.goto(`${route}${diffFragment}`);
    const change = page.getByRole('region', { name: asset, exact: true });
    const viewer = change.getByRole('region', { name: 'Unreal package comparison' });
    expect(fetched).toEqual([]);
    await viewer.getByRole('button', { name: 'Compare Unreal asset' }).click();
    await expect(viewer.getByRole('status')).toContainText('Could not read both');
    await expect(viewer.getByRole('list', { name: 'Dependency changes' })).toHaveCount(0);
    expect(fetched).toEqual([`${base}:${previous}`, `${head}:${asset}`]);
    denyHead = false;
    await viewer.getByRole('button', { name: 'Close Unreal comparison' }).click();
    await viewer.getByRole('button', { name: 'Compare Unreal asset' }).click();
    const list = viewer.getByRole('list', { name: 'Dependency changes' });
    await expect(list).toBeVisible();
    await expect(list.getByRole('listitem').filter({ hasText: '/Script/GameplayTags' })).toContainText('Removed');
    await expect(list.getByRole('listitem').filter({ hasText: '/Script/GRT' })).toContainText('Added');
    await expect(list).not.toContainText('/Script/CoreUObject');
    const properties = viewer.getByRole('list', { name: 'Property changes' });
    await expect(properties.getByRole('listitem').filter({ hasText: 'ParentClass' })).toContainText('/Script/GRT.GRTManager');
    await expect(properties.getByRole('listitem').filter({ hasText: 'NewRow1 · DevComment' })).toContainText('Comment2');
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
    payload = { old: earlierBlueprint, next: blueprint };
    await viewer.getByRole('button', { name: 'Close Unreal comparison' }).click();
    await viewer.getByRole('button', { name: 'Compare Unreal asset' }).click();
    const graphs = viewer.getByRole('region', { name: 'Unreal graph comparison' });
    await expect(graphs).toBeVisible();
    const chooser = graphs.getByLabel('Graph', { exact: true });
    await expect(chooser.locator('option').first()).toBeAttached();
    const pair = graphs.locator('svg[role="img"]');
    await expect(pair).toHaveCount(2);
    const selectEventGraph = async () => {
      const eventGraph = chooser.getByRole('option', { name: /^EventGraph\s+\(/ });
      await expect(eventGraph).toHaveCount(1);
      await chooser.selectOption(await eventGraph.getAttribute('value') ?? '');
    };
    await selectEventGraph();
    await expect(pair.first().locator('path.wire')).toHaveCount(7);
    await expect(pair.last().locator('path.wire')).toHaveCount(7);
    const viewBox = await pair.first().getAttribute('viewBox');
    await graphs.getByRole('button', { name: 'Zoom in' }).click();
    await expect(pair.first()).not.toHaveAttribute('viewBox', viewBox ?? '');
    await expect(pair.first()).toHaveAttribute('viewBox', await pair.last().getAttribute('viewBox') ?? '');
    await expect(graphs).toContainText('0 connection changes');
    await expect(pair.first().locator('[data-node-change="changed"]')).not.toHaveCount(0);
    const createMaterial = graphs.getByLabel('Find node').getByRole('option', { name: /CreateDynamicMaterialInstance/ });
    await expect(createMaterial).not.toHaveCount(0);
    await graphs.getByLabel('Find node').selectOption(await createMaterial.first().getAttribute('value') ?? '');
    await expect(graphs.getByRole('region', { name: 'Before node pins' })).toContainText('M_Gen_Brushes');
    await expect(graphs.getByRole('region', { name: 'After node pins' })).not.toContainText('M_Gen_Brushes');
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);

    payload = { old: oldGraph, next: newGraph };
    await viewer.getByRole('button', { name: 'Close Unreal comparison' }).click();
    await viewer.getByRole('button', { name: 'Compare Unreal asset' }).click();
    await expect(graphs.getByRole('status')).toContainText('Only changes to shared decoded nodes');
    await selectEventGraph();
    await graphs.getByLabel('Find node').selectOption('04FEAF9A4D1B056C73F88BB7EEA1FDD0');
    await expect(graphs.getByRole('region', { name: 'Before node pins' })).toContainText('5.000000');
    await expect(graphs.getByRole('region', { name: 'After node pins' })).toContainText('2.000000');
    await expect(pair.first().locator('[data-node-change="changed"]')).not.toHaveCount(0);

    payload = { old: oldMaterial, next: newMaterial };
    await viewer.getByRole('button', { name: 'Close Unreal comparison' }).click();
    await viewer.getByRole('button', { name: 'Compare Unreal asset' }).click();
    const overrides = viewer.getByRole('region', { name: 'Unreal material instance overrides' });
    await expect(overrides.getByText(/Parent material:/)).toContainText('M_GRT_MWAM_Master');
    const changes = overrides.getByRole('list', { name: 'Changed material overrides' });
    await expect(changes.getByRole('listitem').filter({ hasText: 'SlopePower' })).toContainText('2.5 → 4');
    await expect(changes.getByRole('listitem').filter({ hasText: 'GrassRoughness' })).toContainText('No override → 0.8');
    await expect(changes.getByRole('listitem').filter({ hasText: 'GrassBaseColor' })).toContainText('→ No override');
    payload = { old: materialGraph, next: materialGraph };
    await viewer.getByRole('button', { name: 'Close Unreal comparison' }).click();
    await viewer.getByRole('button', { name: 'Compare Unreal asset' }).click();
    await expect(pair.first().locator('path.wire')).toHaveCount(4);
    await expect(pair.last().locator('path.wire')).toHaveCount(4);
    await expect(graphs).toContainText('0 connection changes');

    payload = { old: oldSound, next: newSound };
    await viewer.getByRole('button', { name: 'Close Unreal comparison' }).click();
    await viewer.getByRole('button', { name: 'Compare Unreal asset' }).click();
    await expect(pair.first().locator('path.wire')).toHaveCount(6);
    await expect(pair.last().locator('path.wire')).toHaveCount(6);
    await expect(graphs).toContainText('3 moved');
    await expect(graphs).toContainText('0 connection changes');
    unrealEnabled = false;
    const refreshed = page.waitForResponse('**/api/v1/preview-plugins');
    await page.evaluate(() => document.dispatchEvent(new Event('visibilitychange')));
    await refreshed;
    await expect(viewer).toHaveCount(0);
    await expect(change.getByText('Binary file changed; no textual diff.')).toBeVisible();
  });
}
