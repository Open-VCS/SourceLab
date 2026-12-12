import { expect, test } from '@playwright/test';

const repo = '00000000-0000-4000-8000-000000000042';
const pull = '00000000-0000-4000-8000-000000000043';
const actor = '00000000-0000-4000-8000-000000000044';
const project = '00000000-0000-4000-8000-000000000045';
const base = 'a'.repeat(64);
const head = 'b'.repeat(64);
const image = 'textures/Diffuse #1.png';
const api = `**/api/v1/repos/${repo}`;
const work = `**/api/v1/user/work/pulls/${pull}`;
const now = '2026-12-01T00:00:00Z';

for (const [width, scheme, route] of [
  [390, 'dark', `/dashboard/pulls/${pull}`],
  [1440, 'light', '/river/renderer/compare'],
] as const) {
  test(`production surface compares pinned raster revisions at ${width}px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 880 });
    await page.emulateMedia({ colorScheme: scheme });
    const [before, after] = await page.evaluate(() => {
      const make = (w: number, h: number, shade: string) => {
        const canvas = document.createElement('canvas');
        canvas.width = w;
        canvas.height = h;
        const ctx = canvas.getContext('2d');
        if (!ctx) throw new Error('Canvas fixture unavailable');
        ctx.fillStyle = shade;
        ctx.fillRect(0, 0, w, h);
        const encoded = canvas.toDataURL('image/png').split(',')[1];
        if (!encoded) throw new Error('Canvas fixture was not encoded');
        return encoded;
      };
      return [make(32, 30, '#a41c32'), make(42, 37, '#271ca4')] as const;
    });
    let rasterEnabled = true;
    await page.route('**/api/v1/preview-plugins', (req) => req.fulfill({ json: {
      plugins: ['raster', 'media', 'glb', 'unreal'].map((id) => ({ id, name: id, description: id, enabled: id === 'raster' && rasterEnabled })),
    } }));
    await page.route('**/api/v1/auth/me', (req) => req.fulfill({ json: { user: { id: actor, username: 'river', email: 'river@example.test' } } }));
    await page.route('**/api/v1/instance', (req) => req.fulfill({ json: { name: 'VersionLab', default_repository_visibility: 'private', allow_public_registration: true } }));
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
      repository_id: repo, base, head, files_changed: 2, additions: 0, deletions: 0,
      files: [
        { path: image, action: 'keep', patch: 'Binary files differ', binary: true, additions: 0, deletions: 0 },
        { path: 'safe-unpreviewed.svg', action: 'keep', patch: 'Binary files differ', binary: true, additions: 0, deletions: 0 },
      ],
    } }));
    const fetched: string[] = [];
    let failHead = width > 500;
    let allowHead: () => void = () => {};
    const headReady = new Promise<void>((resolve) => { allowHead = resolve; });
    await page.route(`${api}/raw?*`, async (req) => {
      const url = new URL(req.request().url());
      expect(url.searchParams.get('path')).toBe(image);
      expect(url.searchParams.get('preview')).toBe('raster');
      const pin = url.searchParams.get('revision') ?? '';
      expect([base, head]).toContain(pin);
      fetched.push(pin);
      if (pin === head) {
        await headReady;
        if (failHead) return req.fulfill({ status: 413, json: { error: 'image exceeds comparison limit' } });
      }
      return req.fulfill({ contentType: 'image/png', body: Buffer.from(pin === head ? after : before, 'base64') });
    });

    await page.route(`${api}/revision-statuses?*`, (req) => req.fulfill({ json: { revision: head, items: [] } }));
    const diffFragment = width < 500 ? `#${encodeURIComponent(`review-file-${encodeURIComponent(image)}`)}` : '';
    await page.goto(`${route}${diffFragment}`);
    const change = page.getByRole('region', { name: image, exact: true });
    const svg = page.getByRole('region', { name: 'safe-unpreviewed.svg', exact: true });
    await expect(svg.getByRole('button', { name: 'Compare image' })).toHaveCount(0);
    expect(fetched).toEqual([]);
    await change.getByRole('button', { name: 'Compare image' }).click();
    const viewer = change.getByRole('region', { name: 'Image comparison' });
    await expect(viewer.getByText('Loading after image…')).toBeVisible();
    await expect(viewer.getByText('32 × 30 px')).toBeVisible();
    allowHead();
    if (failHead) {
      await expect(viewer.getByRole('alert')).toContainText('After image unavailable or too large');
      failHead = false;
      await viewer.getByRole('button', { name: 'Reload image preview' }).click();
    }
    await expect(viewer.getByText('42 × 37 px')).toBeVisible();
    await expect(viewer.getByRole('img', { name: `Before: ${image}` })).toBeVisible();
    await expect(viewer.getByRole('img', { name: `After: ${image}` })).toBeVisible();
    await viewer.getByRole('button', { name: 'Overlay slider' }).click();
    const slider = viewer.getByRole('slider', { name: 'Reveal after image' });
    await slider.focus();
    await slider.press('ArrowRight');
    await expect(slider).toHaveValue('51');
    await expect(viewer.locator('.asset-pane.after')).toHaveCSS('clip-path', 'inset(0px 49% 0px 0px)');
    await viewer.getByRole('button', { name: 'Side by side' }).click();
    await expect(slider).toHaveCount(0);
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
    rasterEnabled = false;
    const refreshed = page.waitForResponse('**/api/v1/preview-plugins');
    await page.evaluate(() => document.dispatchEvent(new Event('visibilitychange')));
    await refreshed;
    await expect(viewer).toHaveCount(0);
    await expect(change.getByText('Binary file changed; no textual diff.')).toBeVisible();
  });
}
