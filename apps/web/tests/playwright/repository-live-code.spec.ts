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

async function codeFixture(page: Page, beforeRoot?: (revision: string) => Promise<void>, pushUpdates = false) {
  let main = mainBase;
  let feature = otherBase;
  let checks = 0;
  const catalogIncludes: string[] = [];
  let holdCatalog: { started: () => void; release: Promise<void> } | undefined;
  let failed = false;
  let rootUnavailable = false;
  let readmeFailed = false;
  let readmeFailInitial = false;
  const readmePins: Array<string | null> = [];
  let historyFailed = false;
  let readmeMissing = false;
  const sidebarRequests: string[] = [];
  const treeRequests: string[] = [];
  const overviewRequests: string[] = [];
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
  await page.route(`${api}/branches`, (route) => route.fulfill({ json: { branches: branches(), push_updates: pushUpdates } }));
  await page.route(`${api}/branch-catalog**`, async (route) => {
    checks++;
    catalogIncludes.push(new URL(route.request().url()).searchParams.get('include') ?? '');
    const snapshot = { branches: branches(), default_id: 'main', can_publish: true };
    const held = holdCatalog;
    holdCatalog = undefined;
    held?.started();
    await held?.release;
    return route.fulfill({ json: snapshot });
  });
  await page.route(`${api}/tree**`, async (route) => {
    const params = new URL(route.request().url()).searchParams;
    const revision = params.get('revision') ?? main;
    const folder = params.get('path') || '';
    if (route.request().headers()['x-sourcelab-web-overview'] === '1') overviewRequests.push(folder + ':' + revision);
    treeRequests.push(`${folder}:${revision}`);
    if (!folder) {
      await beforeRoot?.(revision);
      if (rootUnavailable) return route.fulfill({ status: 503, json: { error: 'Tree unavailable' } });
    }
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
          { path: revision === otherBase ? 'COPYING.md' : 'LICENSE.md', kind: 'file' },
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
    catalogIncludes,
    holdNextCatalog: (started: () => void, release: Promise<void>) => { holdCatalog = { started, release }; },
    treeRequests,
    overviewRequests,
    failRoot: (next: boolean) => { rootUnavailable = next; },
    sidebarRequests,
    failReadme: (next: boolean, includeInitial = false) => { readmeFailed = next; readmeFailInitial = includeInitial; },
    readmePins,
    failHistory: (next: boolean) => { historyFailed = next; },
    omitFeatureReadme: () => { readmeMissing = true; },
  };
}


for (const width of [390, 1440]) {
  test(`root files and license share one tree read at ${width}px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 860 });
    await page.clock.install();
    const fixture = await codeFixture(page);
    const before = page.getByRole('button', { name: 'before.txt', exact: true });
    const after = page.getByRole('button', { name: 'after.txt', exact: true });
    const license = page.getByRole('link', { name: 'License file' });
    await page.goto(path);
    await expect(before).toBeVisible();
    await expect(license).toHaveAttribute('href', new RegExp(mainBase));
    expect(fixture.treeRequests).toEqual([`:${mainBase}`]);

    fixture.advanceMain();
    await page.clock.fastForward(15_100);
    await expect(after).toBeVisible();
    await expect(license).toHaveAttribute('href', new RegExp(mainHead));
    expect(fixture.treeRequests).toEqual([`:${mainBase}`, `:${mainHead}`]);

    await page.reload();
    await expect(after).toBeVisible();
    await expect(license).toHaveAttribute('href', new RegExp(mainHead));
    expect(fixture.treeRequests).toEqual([`:${mainBase}`, `:${mainHead}`, `:${mainHead}`]);

    await page.goto(`${path}?revision=${mainBase}`);
    await expect(before).toBeVisible();
    await expect(license).toHaveAttribute('href', new RegExp(mainBase));
    expect(fixture.treeRequests).toEqual([`:${mainBase}`, `:${mainHead}`, `:${mainHead}`, `:${mainBase}`]);
    expect(fixture.overviewRequests).toEqual([`:${mainBase}`, `:${mainHead}`]);
  });
}

test('a failed shared root read can be retried and restores the license link', async ({ page }) => {
  const fixture = await codeFixture(page);
  fixture.failRoot(true);
  await page.goto(path);
  await expect(page.getByText('Failed to load repository content')).toBeVisible();
  expect(fixture.treeRequests).toEqual([`:${mainBase}`]);
  fixture.failRoot(false);
  await page.getByRole('button', { name: 'Retry', exact: true }).click();
  await expect(page.getByRole('button', { name: 'before.txt', exact: true })).toBeVisible();
  await expect(page.getByRole('link', { name: 'License file' })).toHaveAttribute('href', /file=LICENSE.md/);
  expect(fixture.treeRequests).toEqual([`:${mainBase}`, `:${mainBase}`]);
  expect(fixture.overviewRequests).toEqual([`:${mainBase}`]);
});

test('a late root read cannot replace the license or tree of a different branch', async ({ page }) => {
  const held = Promise.withResolvers<void>();
  const fixture = await codeFixture(page, (pin) => pin === mainBase ? held.promise : Promise.resolve());
  await page.goto(path);
  try {
    await expect.poll(() => fixture.treeRequests).toEqual([`:${mainBase}`]);
    await page.locator('summary.revision-control').click();
    await page.getByRole('link', { name: /feature/ }).click();
    const license = page.getByRole('link', { name: 'License file' });
    await expect(license).toHaveAttribute('href', /file=COPYING.md/);
    const stale = page.waitForResponse((response) => {
      const url = new URL(response.url());
      return url.pathname.endsWith('/tree') && !url.searchParams.has('revision');
    });
    held.resolve();
    await (await stale).finished();
    await page.evaluate(() => new Promise<void>((resolve) => requestAnimationFrame(() => requestAnimationFrame(() => resolve()))));
    await expect(license).toHaveAttribute('href', /file=COPYING.md/);
    await expect(page.getByRole('button', { name: 'LICENSE.md', exact: true })).toHaveCount(0);
    await expect(page.getByRole('button', { name: 'COPYING.md', exact: true })).toBeVisible();
    expect(fixture.treeRequests).toEqual([`:${mainBase}`, `:${otherBase}`]);
  } finally {
    held.resolve();
  }
});

test('production surface follows native default pushes in place and retries a transient tree read', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.emulateMedia({ colorScheme: 'light' });
  await page.clock.install();
  const fixture = await codeFixture(page);
  await page.goto(`${path}?path=src`);
  await expect(page.getByRole('button', { name: 'before.txt', exact: true })).toBeVisible();
  await expect(page.getByText('README Initial main snapshot', { exact: true })).toBeVisible();
  expect([...fixture.treeRequests].sort()).toEqual([`:${mainBase}`, `src:${mainBase}`]);
  await expect(page.getByRole('link', { name: 'License file' })).toHaveAttribute('href', /file=LICENSE.md/);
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
  expect(fixture.overviewRequests).toEqual([]);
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

test('a disabled native watcher stops retrying and falls back to the original Code poll', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  const fixture = await codeFixture(page, undefined, true);
  await page.clock.install();
  let waits = 0;
  await page.route(`${api}/branches/main/updates**`, route => {
    waits++;
    return route.fulfill({ status: 410 });
  });
  await page.goto(`${path}?path=src`);
  await expect(page.getByRole('button', { name: 'before.txt', exact: true })).toBeVisible();
  await expect.poll(fixture.checks).toBe(1); // Only the opt-in bootstrap.
  await page.clock.fastForward(1_100);
  await expect.poll(() => waits).toBe(1);
  await page.clock.runFor(2_000);
  expect(waits).toBe(1);
  fixture.advanceMain();
  await page.clock.fastForward(15_100);
  await expect(page.getByRole('button', { name: 'after.txt', exact: true })).toBeVisible();
  await expect(page.getByText('README New main push', { exact: true })).toBeVisible();
  expect(waits).toBe(1);
  expect(fixture.checks()).toBe(2);
});

async function nextCodeCatalogPoll(page: Page) {
  const response = page.waitForResponse(result => new URL(result.url()).pathname.endsWith('/branch-catalog'));
  await page.clock.fastForward(15_100);
  await (await response).finished();
  // Route interception observes request/response before the component's
  // finally handler has scheduled its next clock tick.
  await page.evaluate(() => new Promise<void>(resolve => requestAnimationFrame(() => requestAnimationFrame(() => resolve()))));
}

test('a quiet native watch leaves idle catalog work unchanged and a missed hook still updates Code', async ({ page }) => {
  await page.clock.install();
  const fixture = await codeFixture(page, undefined, true);
  await page.route(`${api}/branches/main/updates**`, route => route.fulfill({ status: 204 }));
  await page.goto(`${path}?path=src`);
  await expect(page.getByRole('button', { name: 'before.txt', exact: true })).toBeVisible();
  await expect.poll(fixture.checks).toBe(1);
  await nextCodeCatalogPoll(page);
  await expect.poll(fixture.checks).toBe(2);
  expect(fixture.catalogIncludes).toEqual(['', '']);
  fixture.advanceMain(); // No push signal is emitted.
  await nextCodeCatalogPoll(page);
  await expect(page.getByRole('button', { name: 'after.txt', exact: true })).toBeVisible();
  await expect(page.getByText('README New main push', { exact: true })).toBeVisible();
  expect(fixture.catalogIncludes).toEqual(['', '', '']);
});

test('a delayed catalog cannot undo the verified new tree and only overlapping polls reconcile exact branch tips', async ({ page }) => {
  await page.clock.install();
  const fixture = await codeFixture(page, undefined, true);
  const signal = Promise.withResolvers<void>();
  const listening = Promise.withResolvers<void>();
  let sent = false;
  await page.route(`${api}/branches/main/updates**`, async route => {
    if (sent) return route.fulfill({ status: 204 });
    sent = true;
    listening.resolve();
    await signal.promise;
    return route.fulfill({ json: {
      cursor: '10000000-0000-4000-8000-000000000003',
      branch: { id: 'main', name: 'main', category: '', current: true, revision: mainHead },
    } });
  });
  const catalog = Promise.withResolvers<void>();
  const snapshotRead = Promise.withResolvers<void>();
  try {
    await page.goto(`${path}?path=src`);
    await expect(page.getByRole('button', { name: 'before.txt', exact: true })).toBeVisible();
    await expect.poll(fixture.checks).toBe(1);
    await page.clock.runFor(1_100);
    await listening.promise;
    fixture.holdNextCatalog(snapshotRead.resolve, catalog.promise);
    // A foreground wake calls the same fallback refresh without waiting for a
    // whole 15-second interval while the test is deliberately holding a hint.
    await page.evaluate(() => document.dispatchEvent(new Event('visibilitychange')));
    await snapshotRead.promise;
    fixture.advanceMain();
    const delivered = page.waitForResponse(response => new URL(response.url()).pathname.endsWith('/updates') && response.ok());
    signal.resolve();
    expect((await delivered).status()).toBe(200);
    const after = page.getByRole('button', { name: 'after.txt', exact: true });
    await expect(after).toBeVisible();
    await expect(page.getByText('README New main push', { exact: true })).toBeVisible();
    const exactTreeCount = fixture.treeRequests.length;
    const returned = page.waitForResponse(response => new URL(response.url()).pathname.endsWith('/branch-catalog'));
    catalog.resolve();
    await (await returned).finished();
    await page.evaluate(() => new Promise<void>(resolve => requestAnimationFrame(() => requestAnimationFrame(() => resolve()))));
    await expect(after).toBeVisible();
    expect(fixture.treeRequests).toHaveLength(exactTreeCount);
    expect(fixture.catalogIncludes).toEqual(['', '']);
    await nextCodeCatalogPoll(page);
    await expect.poll(fixture.checks).toBe(3);
    expect(fixture.catalogIncludes.at(-1)).toBe('main');
    await nextCodeCatalogPoll(page);
    await expect.poll(fixture.checks).toBe(4);
    expect(fixture.catalogIncludes.at(-1)).toBe('');
    await expect(after).toBeVisible();
  } finally {
    signal.resolve();
    catalog.resolve();
  }
});
