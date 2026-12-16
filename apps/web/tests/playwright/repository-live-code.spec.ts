import { expect, type Page, test } from './fixture';

const repoId = '10000000-0000-4000-8000-000000000001';
const ownerId = '10000000-0000-4000-8000-000000000002';
const path = '/river/aurora';
const api = `**/api/v1/repos/${repoId}`;
const mainBase = 'a'.repeat(64);
const mainHead = 'b'.repeat(64);
const otherBase = 'c'.repeat(64);
const otherHead = 'd'.repeat(64);
const commits = {
  [mainBase]: 'Initial main snapshot',
  [mainHead]: 'New main push',
  [otherBase]: 'Initial feature snapshot',
  [otherHead]: 'New feature push',
};

async function codeFixture(page: Page) {
  let main = mainBase;
  let feature = otherBase;
  let checks = 0;
  let failed = false;
  let readmeFailed = false;
  let readmeFailInitial = false;
  const readmePins: Array<string | null> = [];
  let historyFailed = false;
  let readmeMissing = false;
  const sidebarRequests: string[] = [];
  const treeRequests: string[] = [];
  const branches = () => [
    { id: 'main', name: 'main', category: '', revision: main, current: true },
    { id: 'feature', name: 'feature', category: '', revision: feature, current: false },
  ];
  await page.route('**/api/v1/auth/me', (route) => route.fulfill({
    json: { user: { id: ownerId, username: 'river', email: 'river@example.test' } },
  }));
  await page.route(`**/api/v1/repos/by-path${path}`, (route) => route.fulfill({
    json: {
      id: repoId, project_id: ownerId, owner: 'river', slug: 'aurora', visibility: 'public',
      description: '', archived: false, issues_enabled: true, pulls_enabled: true, lore_remote_url: null,
      provisioning_state: 'active', lore_remote_name: 'river/aurora', created_at: '2026-12-07T12:00:00Z',
    },
  }));
  await page.route(`${api}/permissions`, (route) => route.fulfill({ json: {
    can_view: true, can_write: false, can_admin: false, can_create_issue: false,
    archived: false, issues_enabled: true, pulls_enabled: true,
  } }));
  await page.route(`${api}/branches`, (route) => route.fulfill({ json: { branches: branches() } }));
  await page.route(`${api}/branch-catalog`, (route) => {
    checks++;
    return route.fulfill({ json: { branches: branches(), default_id: 'main', can_publish: true } });
  });
  await page.route(`${api}/tree**`, (route) => {
    const params = new URL(route.request().url()).searchParams;
    const revision = params.get('revision') ?? main;
    const folder = params.get('path') || '';
    treeRequests.push(`${folder}:${revision}`);
    if (failed && folder && revision === mainHead) return route.fulfill({ status: 503, json: { error: 'Tree unavailable' } });
    const entries = folder
      ? [
          { path: `${folder}/${revision === mainHead || revision === otherHead ? 'after' : 'before'}.txt`, kind: 'file' },
          { path: `${folder}/README.md`, kind: 'file' },
        ]
      : [
          { path: 'src', kind: 'dir' },
          { path: `${revision === mainHead || revision === otherHead ? 'after' : 'before'}.txt`, kind: 'file' },
          { path: 'README.md', kind: 'file' },
        ];
    return route.fulfill({ json: { entries, revision, verified_revision: revision } });
  });
  await page.route(`${api}/history**`, (route) => {
    const revision = new URL(route.request().url()).searchParams.get('revision') ?? main;
    sidebarRequests.push(`history:${revision}`);
    if (historyFailed && revision === otherHead) return route.fulfill({ status: 503, json: { error: 'History unavailable' } });
    return route.fulfill({ json: { entries: [{ revision, summary: commits[revision] }], has_more: false, total: 1 } });
  });
  await page.route(`${api}/readme**`, (route) => {
    const params = new URL(route.request().url()).searchParams;
    const pin = params.get('revision');
    const folder = params.get('path');
    const revision = pin ?? main;
    if (folder) {
      expect(folder).toBe('src');
      expect(pin).toBeTruthy();
      return route.fulfill({ json: { path: 'src/README.md', content: `# README ${commits[revision]}`, revision } });
    }
    readmePins.push(pin);
    sidebarRequests.push(`readme:${revision}`);
    if (readmeMissing && revision === otherHead) return route.fulfill({ status: 404, json: { error: 'README not found' } });
    if (readmeFailed && (revision === mainHead || readmeFailInitial)) return route.fulfill({ status: 503, json: { error: 'README unavailable' } });
    return route.fulfill({ json: { path: 'README.md', content: `# README ${commits[revision]}`, revision } });
  });
  await page.route(`${api}/file**`, (route) => {
    const params = new URL(route.request().url()).searchParams;
    const revision = params.get('revision') ?? main;
    return route.fulfill({ json: { path: params.get('path'), revision, is_binary: false, content: `File at ${commits[revision]}\n` } });
  });
  return {
    advanceMain: () => { main = mainHead; },
    advanceFeature: () => { feature = otherHead; },
    failTree: (next: boolean) => { failed = next; },
    checks: () => checks,
    treeRequests,
    sidebarRequests,
    failReadme: (next: boolean, includeInitial = false) => { readmeFailed = next; readmeFailInitial = includeInitial; },
    readmePins,
    failHistory: (next: boolean) => { historyFailed = next; },
    omitFeatureReadme: () => { readmeMissing = true; },
  };
}

test('production surface follows native default pushes in place and retries a transient tree read', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.emulateMedia({ colorScheme: 'light' });
  await page.clock.install();
  const fixture = await codeFixture(page);
  await page.goto(`${path}?path=src`);
  await expect(page.getByRole('button', { name: 'before.txt', exact: true })).toBeVisible();
  await expect(page.getByText('README Initial main snapshot', { exact: true })).toBeVisible();
  const originalReads = fixture.treeRequests.length;
  await page.clock.fastForward(15_100);
  await expect.poll(fixture.checks).toBe(1);
  await expect(page.getByRole('button', { name: 'before.txt', exact: true })).toBeVisible();
  expect(fixture.treeRequests).toHaveLength(originalReads);
  fixture.failTree(true);
  fixture.advanceMain();
  await page.clock.fastForward(15_100);
  await expect.poll(() => fixture.treeRequests.includes(`src:${mainHead}`)).toBe(true);
  await expect(page.getByRole('button', { name: 'before.txt', exact: true })).toBeVisible();
  fixture.failTree(false);
  await page.clock.fastForward(15_100);
  await expect(page.getByRole('button', { name: 'after.txt', exact: true })).toBeVisible();
  await expect(page.getByText('New main push', { exact: true })).toBeVisible();
  await expect(page.getByText('README New main push', { exact: true })).toBeVisible();
  await expect(page).toHaveURL(/[?]path=src$/);
});

test('production surface follows a selected branch but keeps an opened file and old share URLs pinned', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await page.emulateMedia({ colorScheme: 'dark' });
  await page.clock.install();
  const fixture = await codeFixture(page);
  await page.goto(path);
  await page.locator('summary.revision-control').click();
  await page.getByRole('link', { name: /feature/ }).click();
  await expect(page).toHaveURL(/[?]branch=feature$/);
  await page.getByRole('button', { name: 'src', exact: true }).click();
  await expect(page.getByRole('button', { name: 'before.txt', exact: true })).toBeVisible();
  fixture.advanceMain();
  await page.clock.fastForward(15_100);
  await expect.poll(fixture.checks).toBe(1);
  await expect(page.getByText('Initial feature snapshot', { exact: true })).toBeVisible();
  fixture.advanceFeature();
  await page.clock.fastForward(15_100);
  await expect(page.getByRole('button', { name: 'after.txt', exact: true })).toBeVisible();
  await expect(page.getByText('New feature push', { exact: true })).toBeVisible();
  await expect(page.getByRole('link', { name: 'History', exact: true })).toHaveAttribute('href', `${path}/commits?revision=${otherHead}`);
  await expect(page.getByRole('link', { name: otherHead.slice(0, 8), exact: true })).toHaveAttribute('href', `${path}/commits?revision=${otherHead}`);
  await page.getByRole('button', { name: 'after.txt', exact: true }).click();
  await expect(page.getByText('File at New feature push', { exact: true })).toBeVisible();
  await expect(page).toHaveURL(new RegExp(`revision=${otherHead}`));
  const checksWithFileOpen = fixture.checks();
  await page.clock.fastForward(30_100);
  expect(fixture.checks()).toBe(checksWithFileOpen);
  await page.goto(`${path}?branch=feature&revision=${otherBase}&path=src`);
  await expect(page.getByRole('button', { name: 'before.txt', exact: true })).toBeVisible();
  await page.clock.fastForward(30_100);
  expect(fixture.checks()).toBe(checksWithFileOpen);
  await expect(page.getByText('Initial feature snapshot', { exact: true })).toBeVisible();
});

test('production surface retries only unavailable sidebar content after a push', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.clock.install();
  const fixture = await codeFixture(page);
  await page.goto(path);
  await expect(page.getByRole('button', { name: 'before.txt', exact: true })).toBeVisible();
  await expect(page.getByText('README Initial main snapshot', { exact: true })).toBeVisible();

  fixture.failReadme(true);
  fixture.advanceMain();
  await page.clock.fastForward(15_100);
  await expect(page.getByRole('button', { name: 'after.txt', exact: true })).toBeVisible();
  await expect(page.getByText('New main push', { exact: true })).toBeVisible();
  await expect(page.getByText('README could not be loaded.', { exact: true })).toBeVisible();
  await expect(page.getByText('README Initial main snapshot', { exact: true })).toBeVisible();
  const treeCount = fixture.treeRequests.length;
  const requestCount = fixture.sidebarRequests.length;

  fixture.failReadme(false);
  await page.clock.fastForward(15_100);
  await expect(page.getByText('README New main push', { exact: true })).toBeVisible();
  await expect(page.getByText('README could not be loaded.', { exact: true })).toHaveCount(0);
  expect(fixture.sidebarRequests.slice(requestCount)).toEqual([`readme:${mainHead}`]);
  expect(fixture.treeRequests).toHaveLength(treeCount);

  await page.clock.fastForward(15_100);
  await expect.poll(fixture.checks).toBe(3);
  expect(fixture.sidebarRequests).toHaveLength(requestCount + 1);
});

test('production surface retries branch history without retrying an absent README', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await page.emulateMedia({ colorScheme: 'dark' });
  await page.clock.install();
  const fixture = await codeFixture(page);
  await page.goto(`${path}?branch=feature`);
  await expect(page.getByText('README Initial feature snapshot', { exact: true })).toBeVisible();

  fixture.failHistory(true);
  fixture.omitFeatureReadme();
  fixture.advanceFeature();
  await page.clock.fastForward(15_100);
  await expect(page.getByRole('button', { name: 'after.txt', exact: true })).toBeVisible();
  await expect(page.getByText('Repository history could not be loaded.', { exact: true })).toBeVisible();
  await expect(page.getByText('README Initial feature snapshot', { exact: true })).toHaveCount(0);
  const requestCount = fixture.sidebarRequests.length;

  fixture.failHistory(false);
  await page.clock.fastForward(15_100);
  await expect(page.getByText('New feature push', { exact: true })).toBeVisible();
  await expect(page.getByText('Repository history could not be loaded.', { exact: true })).toHaveCount(0);
  expect(fixture.sidebarRequests.slice(requestCount)).toEqual([`history:${otherHead}`]);
});

test('production surface pins a first-load sidebar retry to the observed branch tip', async ({ page }) => {
  await page.clock.install();
  const fixture = await codeFixture(page);
  fixture.failReadme(true, true);
  await page.goto(path);
  await expect(page.getByRole('button', { name: 'before.txt', exact: true })).toBeVisible();
  await expect(page.getByText('README could not be loaded.', { exact: true })).toBeVisible();
  expect(fixture.readmePins).toEqual([null]);
  fixture.failReadme(false);
  await page.clock.fastForward(15_100);
  await expect(page.getByText('README Initial main snapshot', { exact: true })).toBeVisible();
  expect(fixture.readmePins).toEqual([null, mainBase]);
});
