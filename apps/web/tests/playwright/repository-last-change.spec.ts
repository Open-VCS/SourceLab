import { expect, test } from '@playwright/test';

const id = '00000000-0000-4000-8000-000000000042';
const tip = '1'.repeat(64);
const initial = '2'.repeat(64);
const repoPath = '/river/renderer';
const date = '2026-01-01T12:00:00Z';
const scanToken = '00000000-0000-4000-8000-000000000044';

test('production surface loads last-change annotations after the tree and links exact revisions', async ({ page }) => {
  await page.route('**/api/v1/auth/me', (route) => route.fulfill({ status: 401, json: {} }));
  await page.route('**/api/v1/instance', (route) => route.fulfill({ json: {
    name: 'VersionLab', allow_public_registration: true, default_repository_visibility: 'private',
  } }));
  await page.route(`**/api/v1/repos/by-path${repoPath}`, (route) => route.fulfill({ json: {
    id, project_id: '00000000-0000-4000-8000-000000000043', owner: 'river', slug: 'renderer',
    description: '', visibility: 'public', archived: false, issues_enabled: true, pulls_enabled: true,
    provisioning_state: 'active', lore_remote_name: 'river/renderer', lore_remote_url: null,
    created_at: date,
  } }));
  await page.route(`**/api/v1/repos/${id}/permissions`, (route) => route.fulfill({ json: {
    can_view: true, can_write: false, can_admin: false, can_create_issue: false,
    archived: false, issues_enabled: true, pulls_enabled: true,
  } }));
  await page.route(`**/api/v1/repos/${id}/open-counts`, (route) => route.fulfill({ json: { open_issues: 0, open_pull_requests: 0 } }));
  await page.route(`**/api/v1/repos/${id}/history*`, (route) => route.fulfill({ json: { entries: [], has_more: false, total: 0 } }));
  await page.route(`**/api/v1/repos/${id}/readme*`, (route) => route.fulfill({ status: 404, json: { error: 'No README' } }));
  await page.route(`**/api/v1/repos/${id}/branches`, (route) => route.fulfill({ json: { branches: [] } }));
  await page.route(`**/api/v1/repos/${id}/star`, (route) => route.fulfill({ json: { count: 0, starred: false } }));
  await page.route(`**/api/v1/repos/${id}/tree*`, (route) => route.fulfill({ json: {
    entries: [
      { path: 'original.go', kind: 'file' },
      { path: 'docs', kind: 'dir' },
      { path: 'unverified.bin', kind: 'file' },
    ],
    revision: 'HEAD', verified_revision: tip,
  } }));
  await page.route(`**/api/v1/repos/${id}/releases*`, (route) => route.fulfill({ json: { releases: [] } }));
  const requested: Array<{ revision: string | null; cursor: string | null; offset: string | null }> = [];
  let finishScan: () => void = () => {};
  const scanReady = new Promise<void>((resolve) => { finishScan = resolve; });
  await page.route(`**/api/v1/repos/${id}/last-changes*`, async (route) => {
    const url = new URL(route.request().url());
    const cursor = url.searchParams.get('cursor');
    requested.push({ revision: url.searchParams.get('revision'), cursor, offset: url.searchParams.get('offset') });
    await scanReady;
    return route.fulfill({ json: cursor ? {
      revision: tip, complete: false, changes: [
        { path: 'original.go', revision: initial, summary: 'Original program', committed_at: date },
      ],
    } : {
      revision: tip, complete: false, cursor: scanToken, changes: [
        { path: 'docs', revision: tip, summary: 'Revise nested guides', committed_at: date },
      ],
    } });
  });
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto(`${repoPath}?revision=${tip}`);
  const tree = page.getByRole('table', { name: 'Files and directories' });
  await expect(tree.getByRole('button', { name: 'original.go' })).toBeVisible();
  await expect(page.getByText('Loading last changes…')).toBeVisible();
  await expect(tree.getByRole('link', { name: 'Original program' })).toHaveCount(0);
  finishScan();
  const original = tree.getByRole('row').filter({ hasText: 'original.go' });
  const docs = tree.getByRole('row').filter({ hasText: 'docs' });
  const unknown = tree.getByRole('row').filter({ hasText: 'unverified.bin' });
  await expect(original.getByRole('link', { name: 'Original program' }))
    .toHaveAttribute('href', `${repoPath}/commits?revision=${initial}`);
  await expect(docs.getByRole('link', { name: 'Revise nested guides' }))
    .toHaveAttribute('href', `${repoPath}/commits?revision=${tip}`);
  await expect(docs.locator('time')).toHaveAttribute('datetime', date);
  await expect(unknown.getByRole('link')).toHaveCount(0);
  await expect(page.getByText('Last changes are shown where recent history could verify them.')).toBeVisible();
  expect(requested).toEqual([
    { revision: tip, cursor: null, offset: null },
    { revision: tip, cursor: scanToken, offset: '1' },
  ]);
  for (const width of [390, 320]) {
    await page.setViewportSize({ width, height: 880 });
    await expect(docs.getByRole('link')).toBeVisible();
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
  }
});
