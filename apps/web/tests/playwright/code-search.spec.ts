import { expect, test } from './fixture';

const repo = '00000000-0000-4000-8000-000000000011';
const user = '00000000-0000-4000-8000-000000000012';
const revision = 'a'.repeat(64);
const branch = 'b'.repeat(32);
const directory = 'src/Game/Tools & Art';
const nestedFile = `${directory}/tools.cpp`;

test.use({ hasTouch: true });

for (const { width, theme } of [{ width: 390, theme: 'dark' }, { width: 1440, theme: 'light' }] as const) {
test(`production surface scopes exact-pinned code search at ${width}px (${theme})`, async ({ page, context, baseURL }) => {
  if (!baseURL) throw Error('Preview URL required');
  await page.setViewportSize({ width, height: 850 });
  await page.emulateMedia({ colorScheme: theme });
  await context.addCookies([{ name: 'sourcelab_csrf', value: 'search-fixture', url: baseURL }]);
  const api = `**/api/v1/repos/${repo}`;
  await page.route('**/api/v1/auth/me', (route) => route.fulfill({ json: { user: { id: user, username: 'river', email: 'river@example.test' } } }));
  await page.route('**/api/v1/instance', (route) => route.fulfill({ json: {
    name: 'SourceLab', default_repository_visibility: 'private', allow_public_registration: true,
  } }));
  await page.route('**/api/v1/user/work/recent', (route) => route.fulfill({ status: 204 }));
  await page.route('**/api/v1/repos/by-path/river/search-fixture', (route) => route.fulfill({ json: {
    id: repo, project_id: user, owner: 'river', slug: 'search-fixture', description: '', visibility: 'private',
    archived: false, provisioning_state: 'active', issues_enabled: true, pulls_enabled: true,
    lore_remote_name: 'river/search-fixture', lore_remote_url: null, created_at: '2026-12-08T15:00:00Z',
  } }));
  await page.route(`${api}/permissions`, (route) => route.fulfill({ json: {
    can_view: true, can_write: false, can_admin: false, can_create_issue: false,
    archived: false, issues_enabled: true, pulls_enabled: true,
  } }));
  await page.route(`${api}/open-counts`, (route) => route.fulfill({ json: { open_issues: 0, open_pull_requests: 0 } }));
  await page.route(`${api}/branches`, (route) => route.fulfill({ json: {
    branches: [{ id: branch, name: 'main', category: '', current: true, revision }],
  } }));
  const coverage = { indexed: 2, source_bytes: 182, excluded: 2, limited: 1 };
  let builds = 0;
  const builtFolders = new Set<string>();
  await page.route(`${api}/code-search/build`, (route) => {
    builds++;
    expect(route.request().method()).toBe('POST');
    expect(route.request().headers()['x-csrf-token']).toBe('search-fixture');
    const payload = route.request().postDataJSON();
    const folder = payload.folder ?? '';
    expect(payload).toEqual({ branch_id: branch, revision, ...(folder ? { folder } : {}) });
    builtFolders.add(folder);
    return route.fulfill({ status: 202, json: { stage: 'building', revision, coverage, folder } });
  });
  await page.route(`${api}/code-search?*`, (route) => {
    const query = new URL(route.request().url()).searchParams;
    expect(query.get('branch_id')).toBe(branch);
    expect(query.get('revision')).toBe(revision);
    const folder = query.get('folder') ?? '';
    if (query.has('q')) {
      expect(query.get('q')).toBe('std::vector');
      expect(builtFolders.has(folder)).toBe(true);
      return route.fulfill({ json: { stage: 'ready', revision, coverage, folder, truncated: false,
        items: [
          { path: folder ? 'src/Game/scoped.cpp' : 'src/test.cpp', line: 7, text: '<b>std::vector</b>' },
          { path: folder ? nestedFile : 'root.cpp', line: 2, text: 'std::vector<int> points;' },
        ],
      } });
    }
    return route.fulfill({ json: { stage: builtFolders.has(folder) ? 'ready' : 'missing', revision, coverage, folder } });
  });

  await page.route(`${api}/history?*`, (route) => route.fulfill({ json: { entries: [], total: 0, has_more: false } }));
  await page.route(`${api}/file?*`, (route) => {
    const params = new URL(route.request().url()).searchParams;
    expect(params.get('revision')).toBe(revision);
    expect(params.get('path')).toBe(nestedFile);
    return route.fulfill({ json: {
      path: nestedFile, revision, is_binary: false, content: '#include <vector>\nstd::vector<int> points;',
    } });
  });
  await page.route(`${api}/tree?*`, (route) => {
    const params = new URL(route.request().url()).searchParams;
    expect(params.get('revision')).toBe(revision);
    const path = params.get('path') ?? '';
    expect(['', directory]).toContain(path);
    return route.fulfill({ json: {
      entries: path ? [{ kind: 'file', path: nestedFile }] : [{ kind: 'dir', path: 'src' }],
      revision, verified_revision: revision,
    } });
  });

  await page.goto('/river/search-fixture/code-search');
  const button = page.getByRole('button', { name: 'Build index', exact: true });
  await expect(button).toBeVisible();
  expect(builds).toBe(0);
  await button.press('Enter');
  await expect(page.getByText('Coverage is partial.', { exact: false })).toBeVisible();
  await page.getByRole('searchbox', { name: 'Search text' }).fill('std::vector');
  await page.getByRole('button', { name: 'Search code', exact: true }).press('Enter');
  await expect(page.getByRole('link', { name: 'src/test.cpp:7' })).toHaveAttribute('href',
    `/river/search-fixture?file=src%2Ftest.cpp&revision=${revision}&line=7&path=src#L7`);
  await expect(page.getByRole('link', { name: 'root.cpp:2' })).toHaveAttribute('href',
    `/river/search-fixture?file=root.cpp&revision=${revision}&line=2#L2`);
  await expect(page.getByText('<b>std::vector</b>', { exact: true })).toBeVisible();
  await page.getByLabel('Limit to folder').fill('../other-repo');
  await page.getByRole('button', { name: 'Apply folder' }).click();
  await expect(page.getByRole('alert')).toContainText('repository-relative folder');
  expect(builds).toBe(1);
  await page.getByLabel('Limit to folder').fill('src/Game/');
  await page.getByRole('button', { name: 'Apply folder' }).click();
  await expect(page.getByText('src/Game', { exact: true })).toBeVisible();
  await expect(page.getByRole('link', { name: 'src/test.cpp:7' })).toHaveCount(0);
  await button.click();
  await expect(page.getByRole('button', { name: 'Search code', exact: true })).toBeEnabled();
  await page.getByRole('button', { name: 'Search code', exact: true }).click();
  await expect(page.getByRole('link', { name: 'src/Game/scoped.cpp:7' })).toHaveAttribute('href',
    `/river/search-fixture?file=src%2FGame%2Fscoped.cpp&revision=${revision}&line=7&path=src%2FGame#L7`);
  expect(builds).toBe(2);
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);

  // Back belongs to the matched file's directory, not the search scope or repository root.
  const result = page.getByRole('link', { name: `${nestedFile}:2`, exact: true });
  if (width === 390) await result.tap();
  else await result.press('Enter');
  const selected = page.getByRole('button', { name: 'Select line 2', exact: true });
  const parent = page.getByRole('navigation', { name: 'Repository path' })
    .getByRole('link', { name: 'Tools & Art', exact: true });
  await expect(selected).toHaveAttribute('aria-pressed', 'true');
  await expect(parent).toBeVisible();
  const back = page.getByRole('link', { name: 'Back to directory', exact: true });
  if (width === 390) await back.tap();
  else await back.press('Enter');
  await expect(page).toHaveURL(`/river/search-fixture?${new URLSearchParams({ revision, path: directory })}`);
  await expect(page.getByRole('button', { name: 'tools.cpp', exact: true })).toBeVisible();
  await page.goBack();
  await expect(parent).toBeVisible();
  await expect(selected).toHaveAttribute('aria-pressed', 'true');
  expect(new URL(page.url()).hash).toBe('#L2');
});
}
