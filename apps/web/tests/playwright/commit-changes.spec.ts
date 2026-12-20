import { expect, test } from './fixture';

const repo = '00000000-0000-4000-8000-000000000052';
const repoPath = '/river/game';
const head = 'a'.repeat(64);
const first = 'b'.repeat(64);
const second = 'c'.repeat(64);
const summary = 'Update VehicleMaterialInterfaceOverrideParamsWithoutChangingExistingSerializationAndImportSettings';
const filePath = 'Engine/Plugins/GameTools/Source/LevelTools/Material/VehicleMaterialInterfaceOverrideParams_Standard_RoughnessMap.txt';
// A valid username at the maximum length, using wide glyphs.
const author = 'w'.repeat(39);
const now = '2026-12-01T00:00:00Z';
const parentPath = 'art & guides';
const nestedFile = `${parentPath}/tools & settings.txt`;
const nestedContent = 'The original art tool settings';
const api = `**/api/v1/repos/${repo}`;

for (const sample of [
  { width: 1440, theme: 'light', link: summary, keyboard: false },
  { width: 390, theme: 'dark', link: head.slice(0, 8), keyboard: false },
  { width: 320, theme: 'light', link: summary, keyboard: true },
] as const) {
  test(`production surface: open real commit detail links and change parents at ${sample.width}px`, async ({ page }) => {
    await page.setViewportSize({ width: sample.width, height: 850 });
    await page.emulateMedia({ colorScheme: sample.theme });

    await page.route('**/api/v1/instance', (route) => route.fulfill({ json: { name: 'SourceLab', default_repository_visibility: 'public' } }));
    await page.route('**/api/v1/auth/me', (route) => route.fulfill({ status: 401, json: { error: 'Not signed in' } }));
    await page.route('**/api/v1/repos/by-path/river/game', (route) => route.fulfill({ json: {
      id: repo, project_id: '00000000-0000-4000-8000-000000000053', owner: 'river', slug: 'game',
      description: '', visibility: 'public', archived: false, issues_enabled: true, pulls_enabled: true,
      lore_remote_name: 'river/game', provisioning_state: 'active', lore_remote_url: null, created_at: now,
    } }));
    await page.route(`${api}/permissions`, (route) => route.fulfill({ json: {
      can_view: true, can_write: false, can_admin: false, can_create_issue: false, archived: false, issues_enabled: true, pulls_enabled: true,
    } }));
    await page.route(`${api}/open-counts`, (route) => route.fulfill({ json: { open_issues: 0, open_pull_requests: 0 } }));
    await page.route(`${api}/history?*`, (route) => route.fulfill({ json: {
      entries: [{ revision: head, summary }, { revision: first, summary: 'Initial import' }], total: 2, has_more: false,
    } }));
    await page.route(`${api}/revision-statuses?*`, (route) => {
      const revision = new URL(route.request().url()).searchParams.get('revision');
      return route.fulfill({ json: { revision, items: [{ context: 'asset-tests', state: 'success', description: 'Verified', target_url: '', updated_at: 1796083200 }] } });
    });
    await page.route(`${api}/commit-details?*`, (route) => {
      const params = new URL(route.request().url()).searchParams;
      const revision = params.get('revision');
      if (revision === first) return route.fulfill({ json: {
        revision, summary: 'Initial import', parents: [], selected_parent: 0, initial_files: [nestedFile, 'root.txt'],
      } });
      if (revision !== head) return route.fulfill({ status: 404, json: { error: 'Commit not found' } });
      const chosen = params.get('parent') === '2' ? 2 : 1;
      const change = chosen === 1 ? 'first parent content' : 'second parent content';
      return route.fulfill({ json: {
        revision, summary, author, committed_at: now, parents: [first, second], selected_parent: chosen,
        comparison: {
          repository_id: repo, base: chosen === 1 ? first : second, head, files_changed: 1, additions: 1, deletions: 0,
          files: [{ path: filePath, action: 'add', patch: `@@ -0,0 +1 @@\n+${change}`, binary: false, additions: 1, deletions: 0 }],
        },
      } });
    });

    await page.route(`${api}/tree?*`, (route) => {
      const params = new URL(route.request().url()).searchParams;
      expect(params.get('revision')).toBe(first);
      const folder = params.get('path') ?? '';
      expect(['', parentPath]).toContain(folder);
      return route.fulfill({ json: {
        entries: folder ? [{ kind: 'file', path: nestedFile }] : [{ kind: 'dir', path: parentPath }],
        revision: first, verified_revision: first,
      } });
    });
    await page.route(`${api}/file?*`, (route) => {
      const params = new URL(route.request().url()).searchParams;
      expect(params.get('revision')).toBe(first);
      expect(params.get('path')).toBe(nestedFile);
      return route.fulfill({ json: {
        path: nestedFile, content: nestedContent, is_binary: false, revision: first,
      } });
    });

    const href = `${repoPath}/commits/${head}`;
    await page.goto(`${repoPath}/commits?revision=${head}`);
    // Previously shared status links still open the correct status, while both
    // new row links point to the same immutable changes page.
    await expect(page.getByText('asset-tests')).toBeVisible();
    await expect(page.getByRole('link', { name: summary })).toHaveAttribute('href', href);
    await expect(page.getByRole('link', { name: head.slice(0, 8) })).toHaveAttribute('href', href);
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(sample.width);
    const detailLink = page.getByRole('link', { name: sample.link, exact: true });
    if (sample.keyboard) await detailLink.press('Enter');
    else await detailLink.click();
    await expect(page).toHaveURL(new RegExp(`/commits/${head}$`));
    const detail = page.getByRole('region', { name: 'Commit details' });
    await expect(detail.getByRole('heading', { name: summary, exact: true })).toBeVisible();
    await expect(detail.getByText(head, { exact: true })).toBeVisible();
    await expect(detail.getByText(author, { exact: true })).toBeVisible();
    await expect(detail.getByRole('link', { name: 'Browse files at this revision' })).toHaveAttribute('href', `${repoPath}?revision=${head}`);
    await expect(detail.getByText(filePath, { exact: true })).toBeVisible();
    await page.evaluate(() => document.fonts.ready);
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(sample.width);
    await expect(page.getByText('asset-tests')).toBeVisible();
    await expect(page.getByRole('link', { name: 'Compare with first parent' })).toHaveAttribute('aria-current', 'true');
    await expect(page.getByText('first parent content')).toBeVisible();
    await page.getByRole('link', { name: 'Compare with second parent' }).click();
    await expect(page.getByText('second parent content')).toBeVisible();
    await expect(page.getByText('first parent content')).toHaveCount(0);
    await expect(page.getByRole('link', { name: 'Compare with second parent' })).toHaveAttribute('aria-current', 'true');
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
    await page.getByRole('link', { name: 'Open parent commit bbbbbbbb' }).click();
    await expect(page.getByText('Initial commit. Files added to an empty tree.')).toBeVisible();
    await expect(page.getByRole('link', { name: 'root.txt', exact: true })).toHaveAttribute(
      'href', `${repoPath}?revision=${first}&file=root.txt`,
    );
    const nested = page.getByRole('link', { name: nestedFile, exact: true });
    if (sample.keyboard) await nested.press('Enter');
    else await nested.click();
    await expect(page.getByRole('heading', { name: 'tools & settings.txt', exact: true })).toBeVisible();
    await expect(page.getByText(nestedContent, { exact: true })).toBeVisible();
    const folder = page.getByRole('navigation', { name: 'Repository path' }).getByRole('link', { name: parentPath, exact: true });
    await expect.soft(folder).toBeVisible({ timeout: 1500 });
    const back = page.getByRole('link', { name: 'Back to directory', exact: true });
    if (sample.keyboard) await back.press('Enter');
    else await back.click();
    await expect(page).toHaveURL(`${repoPath}?${new URLSearchParams({ revision: first, path: parentPath })}`, { timeout: 2000 });
    await expect(page.getByRole('button', { name: 'tools & settings.txt', exact: true })).toBeVisible();
    await page.goBack();
    await expect(page.getByText(nestedContent, { exact: true })).toBeVisible();
    await expect(folder).toBeVisible();
    await page.goto(`${repoPath}/commits/${'d'.repeat(64)}`);
    await expect(page.getByRole('heading', { name: 'Commit unavailable' })).toBeVisible();
    await expect(page.getByRole('link', { name: 'All commits' })).toHaveAttribute('href', `${repoPath}/commits`);
  });
}
