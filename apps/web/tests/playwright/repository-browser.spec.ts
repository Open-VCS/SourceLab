import { expect, type Page, type Route, test } from './fixture';

const repositoryId = '00000000-0000-4000-8000-000000000042';
const repository = {
  id: repositoryId,
  project_id: '00000000-0000-4000-8000-000000000043',
  owner: 'preview-user',
  description: '',
  archived: false,
  issues_enabled: true,
  pulls_enabled: true,
  lore_remote_url: null,
  slug: 'dogfooding-mvp',
  visibility: 'public',
  provisioning_state: 'active',
  lore_remote_name: 'dogfooding-mvp',
  created_at: '2026-07-23T00:00:00Z',
};

const rootEntries = [
  { path: 'docs', kind: 'dir' },
  { path: 'image.bin', kind: 'file' },
] as const;

const childEntries = [{ path: 'docs/hello.txt', kind: 'file' }] as const;
const evidenceDirectory = 'test-results/repository-browser-captures';

const fulfillJson = async (
  route: Route,
  body: unknown,
  status = 200,
): Promise<void> => {
  await route.fulfill({
    status,
    contentType: 'application/json',
    body: JSON.stringify(body),
  });
};

const installAuthenticatedRepositoryRoutes = async (
  page: Page,
  options: {
    readonly provisioningState?: string;
    readonly emptyRoot?: boolean;
    readonly historyError?: boolean;
    readonly malformedTree?: boolean;
    readonly readmeNotFound?: boolean;
  } = {},
): Promise<void> => {
  await page.route('**/api/v1/auth/me**', (route) =>
    fulfillJson(route, {
      user: {
        id: '00000000-0000-4000-8000-000000000001',
        username: 'preview-user',
        email: 'preview@example.com',
      },
    }),
  );
  await page.route(`**/api/v1/repos/${repositoryId}/permissions`, (route) =>
    fulfillJson(route, {
      can_view: true,
      can_write: true,
      can_admin: true,
      can_create_issue: true,
      archived: false,
      issues_enabled: true,
      pulls_enabled: true,
    }),
  );
  await page.route(
    '**/api/v1/repos/by-path/preview-user/dogfooding-mvp',
    (route) =>
      fulfillJson(route, {
        ...repository,
        provisioning_state:
          options.provisioningState ?? repository.provisioning_state,
      }),
  );
  await page.route(`**/api/v1/repos/${repositoryId}/history**`, (route) =>
    options.historyError
      ? fulfillJson(route, { error: 'History unavailable' }, 503)
      : fulfillJson(route, {
          entries: [
            {
              revision: 'abcdef0123456789',
              summary: 'baseline repository state',
            },
          ],
          has_more: false,
          total: 1,
        }),
  );
  await page.route(`**/api/v1/repos/${repositoryId}/readme**`, (route) =>
    options.readmeNotFound
      ? fulfillJson(route, { error: 'README not found' }, 404)
      : fulfillJson(route, { path: 'README.md', content: '# Dogfooding MVP' }),
  );
  await page.route(`**/api/v1/repos/${repositoryId}/tree**`, async (route) => {
    if (options.malformedTree) {
      await fulfillJson(route, { invalid: true });
      return;
    }
    const path = new URL(route.request().url()).searchParams.get('path');
    const entries = options.emptyRoot
      ? []
      : path === 'docs'
        ? childEntries
        : rootEntries;
    await fulfillJson(route, { entries, revision: 'abcdef0123456789' });
  });
  await page.route(`**/api/v1/repos/${repositoryId}/file**`, (route) => {
    const path = new URL(route.request().url()).searchParams.get('path');
    if (path === 'docs/hello.txt') {
      return fulfillJson(route, {
        path,
        content: 'hello from Lore\n',
        is_binary: false,
        revision: 'abcdef0123456789',
      });
    }
    return fulfillJson(route, {
      path,
      content: '',
      is_binary: true,
      revision: 'abcdef0123456789',
    });
  });
};

const openRepository = async (page: Page, width = 1280): Promise<void> => {
  await page.setViewportSize({ width, height: 900 });
  await page.goto('/preview-user/dogfooding-mvp');
  await expect(
    page.getByRole('heading', { level: 1, name: 'dogfooding-mvp' }),
  ).toBeVisible();
};

const capture = async (
  page: Page,
  name: string,
  width: 375 | 768 | 1280,
): Promise<void> => {
  await page.setViewportSize({ width, height: 900 });
  await page.screenshot({
    path: `${evidenceDirectory}/${name}-${width}.png`,
    fullPage: true,
  });
};

test.beforeEach(async ({ page }, testInfo) => {
  testInfo.setTimeout(15_000);
  await page.context().tracing.start({ screenshots: true, snapshots: true });
  await installAuthenticatedRepositoryRoutes(page);
  testInfo.attachments.push({
    name: 'fixture',
    contentType: 'text/plain',
    body: Buffer.from(
      'authenticated preview routes: auth/me, repository, tree, history, README, file',
    ),
  });
});

test.afterEach(async ({ page }, testInfo) => {
  await page.context().tracing.stop({
    path: `${evidenceDirectory}/${testInfo.title.replaceAll(/[^a-z0-9]+/gi, '-').toLowerCase()}.trace.zip`,
  });
});

test('baseline: authenticated repository metadata and root tree render', async ({
  page,
}) => {
  await openRepository(page);

  await expect(
    page
      .getByRole('navigation', { name: 'Breadcrumb' })
      .getByRole('link', { name: 'preview-user' }),
  ).toHaveText('preview-user');
  await expect(
    page.getByRole('heading', { level: 1, name: 'dogfooding-mvp' }),
  ).toBeVisible();
  await expect(page.getByRole('button', { name: 'docs' })).toBeVisible();
  await expect(page.getByRole('button', { name: 'image.bin' })).toBeVisible();
  await expect(page.getByText('baseline repository state')).toBeVisible();
  await expect(page.getByRole('link', { name: '1 commit' })).toBeVisible();
  await expect(page.getByRole('heading', { name: 'README' })).toBeVisible();
  await expect(
    page.getByRole('heading', { name: 'Dogfooding MVP' }),
  ).toBeVisible();
  await capture(page, 'baseline-root', 375);
  await capture(page, 'baseline-root', 768);
  await capture(page, 'baseline-root', 1280);
});

test('directory navigation exposes the child tree and a breadcrumb location', async ({
  page,
}) => {
  await openRepository(page);

  await page.getByRole('button', { name: 'docs' }).click();
  await expect(page.getByRole('button', { name: 'hello.txt' })).toBeVisible();
  await capture(page, 'directory-navigation', 375);
  await expect(
    page.getByRole('link', { name: 'docs', exact: true }),
  ).toBeVisible();
});

async function openLongTree(page: Page, width: number) {
  // Keep the page tall even while the old rows are replaced by the loading state.
  await page.route(`**/api/v1/repos/${repositoryId}/readme**`, (route) =>
    fulfillJson(route, { path: 'README.md', content: 'Project documentation.\n\n'.repeat(100) }),
  );
  await page.route(`**/api/v1/repos/${repositoryId}/tree**`, (route) => {
    const path = new URL(route.request().url()).searchParams.get('path');
    const folders = Array.from({ length: 60 }, (_, i) => ({
      path: `${path ? 'docs/' : ''}assets-${i}`,
      kind: 'dir',
    }));
    return fulfillJson(route, {
      entries: [...folders, ...(path ? childEntries : rootEntries)],
      revision: 'abcdef0123456789',
    });
  });
  await openRepository(page, width);
}

test('keyboard navigation keeps focus in Code when rows are replaced', async ({ page }) => {
  await openLongTree(page, 1280);
  const docs = page.getByRole('button', { name: 'docs' });
  const directory = page.getByRole('region', { name: 'docs', exact: true });
  const file = page.getByRole('button', { name: 'hello.txt' });
  await docs.focus();
  await expect(page.getByRole('navigation', { name: 'Repository path' })).not.toBeInViewport();
  await docs.press('Enter');
  await expect(file).toBeVisible();
  await expect(directory).toBeFocused();
  await page.keyboard.press('Tab');
  await expect(page.getByRole('button', { name: 'Parent directory' })).toBeFocused();
  await file.press('Enter');
  const back = page.getByRole('link', { name: 'Back to directory' });
  await expect(back).toBeVisible();
  await expect(directory).toBeFocused();
  await page.keyboard.press('Tab');
  await expect(back).toBeFocused();
  await back.press('Enter');
  await expect(file).toBeVisible();
  await expect(directory).toBeFocused();
});

test.describe('touch navigation in a long repository tree', () => {
  test.use({ hasTouch: true });
  test('opening a folder or file reveals its location, not the old scroll position', async ({ page }) => {
    await openLongTree(page, 375);
    const path = page.getByRole('navigation', { name: 'Repository path' });
    await page.getByRole('button', { name: 'docs' }).tap();
    const file = page.getByRole('button', { name: 'hello.txt' });
    await expect(file).toBeVisible();
    await expect(path.getByRole('link', { name: 'docs' })).toBeInViewport({ ratio: 1 });
    await expect(page.getByRole('button', { name: 'Parent directory' })).toBeInViewport({ ratio: 1 });
    await file.tap();
    await expect(page.getByRole('heading', { name: 'hello.txt' })).toBeInViewport({ ratio: 1 });
    await expect(page.getByRole('link', { name: 'Back to directory' })).toBeInViewport({ ratio: 1 });
  });
});

test('production surface: narrow file rows keep complete filenames above linked commit details', async ({ page }) => {
  const path = 'VehicleMaterialInterfaceOverrideParams_Standard_RoughnessMap.tga';
  const revision = '1'.repeat(64);
  const commit = '2'.repeat(64);
  const summary = 'Update internationalisation and validation across the component';
  const committed_at = '2026-01-01T12:00:00Z';
  const api = `**/api/v1/repos/${repositoryId}`;
  await page.route(`${api}/tree**`, (route) => fulfillJson(route, {
    revision, verified_revision: revision, entries: [...rootEntries, { path, kind: 'file' }],
  }));
  await page.route(`${api}/last-changes*`, (route) => fulfillJson(route, {
    revision, complete: true, changes: [{ path, revision: commit, summary, committed_at }],
  }));
  await openRepository(page, 320);
  const tree = page.getByRole('table', { name: 'Files and directories' });
  const row = tree.getByRole('row').filter({ hasText: path });
  const file = row.getByRole('button', { name: path, exact: true });
  const link = row.getByRole('link', { name: summary });
  await expect(link).toHaveAttribute('href', `/preview-user/dogfooding-mvp/commits?revision=${commit}`);
  await expect(row.locator('time')).toHaveAttribute('datetime', committed_at);
  await page.evaluate(() => document.fonts.ready);
  for (const width of [320, 390, 1440]) {
    await page.setViewportSize({ width, height: 900 });
    const [tableBox, fileBox, linkBox, dateBox] = await Promise.all(
      [tree, file, link, row.locator('time')].map((locator) => locator.boundingBox()),
    );
    if (!tableBox || !fileBox || !linkBox || !dateBox) throw new Error('Missing file row content');
    expect(linkBox.x + linkBox.width).toBeLessThanOrEqual(dateBox.x);
    expect(dateBox.x + dateBox.width).toBeLessThanOrEqual(tableBox.x + tableBox.width);
    if (width === 1440) {
      expect(fileBox.x + fileBox.width).toBeLessThanOrEqual(linkBox.x);
    } else {
      expect(fileBox.width).toBeCloseTo(tableBox.width, 0);
      expect(fileBox.y + fileBox.height).toBeLessThanOrEqual(linkBox.y);
      expect(fileBox.height).toBeLessThan(80);
    }
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(width);
  }
  await page.setViewportSize({ width: 320, height: 900 });
  await file.press('Tab');
  await expect(link).toBeFocused();
  await page.keyboard.press('Shift+Tab');
  await expect(file).toBeFocused();
  await page.keyboard.press('Enter');
  await expect(page.getByRole('heading', { name: path, exact: true })).toBeVisible();
  expect(new URL(page.url()).searchParams.get('file')).toBe(path);
});

test('text file navigation displays the exact text response', async ({
  page,
}) => {
  await openRepository(page);
  await page.getByRole('button', { name: 'docs' }).click();
  await page.getByRole('button', { name: 'hello.txt' }).click();

  await expect(page.getByRole('heading', { name: 'hello.txt' })).toBeVisible();
  await expect(page.getByText('hello from Lore')).toBeVisible();
  await capture(page, 'text-file', 1280);
});

test('binary file navigation gives a factual binary notice', async ({
  page,
}) => {
  await openRepository(page);
  await page.getByRole('button', { name: 'image.bin' }).click();

  await expect(page.getByRole('heading', { name: 'image.bin' })).toBeVisible();
  await expect(
    page.getByText('Binary file cannot be displayed in the browser.'),
  ).toBeVisible();
  await capture(page, 'binary-file', 375);
});

test('malformed tree responses produce a visible repository content error', async ({
  page,
}) => {
  await page.unrouteAll();
  await installAuthenticatedRepositoryRoutes(page, { malformedTree: true });
  await openRepository(page);

  await expect(page.getByRole('alert')).toContainText(
    'Failed to load repository content',
  );
  await capture(page, 'malformed-tree', 1280);
});

test('history failure leaves the repository visible with a concise content warning', async ({
  page,
}) => {
  await page.unrouteAll();
  await installAuthenticatedRepositoryRoutes(page, { historyError: true });
  await openRepository(page);

  await expect(
    page.getByRole('heading', { level: 1, name: 'dogfooding-mvp' }),
  ).toBeVisible();
  await expect(page.getByRole('alert')).toHaveText(
    'Repository history could not be loaded.',
  );
  await expect(page.getByRole('button', { name: 'docs' })).toBeVisible();
  await capture(page, 'history-warning', 768);
});

test('missing README is an expected absence without a content warning', async ({
  page,
}) => {
  await page.unrouteAll();
  await installAuthenticatedRepositoryRoutes(page, { readmeNotFound: true });
  await openRepository(page);

  await expect(
    page.getByRole('heading', { level: 1, name: 'dogfooding-mvp' }),
  ).toBeVisible();
  await expect(page.getByRole('alert')).toHaveCount(0);
});

test('empty root shows a factual empty-directory state', async ({ page }) => {
  await page.unrouteAll();
  await installAuthenticatedRepositoryRoutes(page, { emptyRoot: true });
  await openRepository(page);

  await expect(
    page.getByText('This managed Lore directory contains no files.'),
  ).toBeVisible();
  await expect(page.getByText(/Upload files to get started/i)).toHaveCount(0);
  await capture(page, 'empty-root', 375);
});

test('back and breadcrumb navigation recover the root tree after entering docs', async ({
  page,
}) => {
  await openRepository(page);
  await page.getByRole('button', { name: 'docs' }).click();
  await expect(page.getByRole('button', { name: 'hello.txt' })).toBeVisible();

  await page
    .getByRole('navigation', { name: 'Repository path' })
    .getByRole('link', { name: 'dogfooding-mvp', exact: true })
    .click();
  await expect(page.getByRole('button', { name: 'image.bin' })).toBeVisible();
  await page.goBack();
  await expect(page.getByRole('button', { name: 'hello.txt' })).toBeVisible();
  await capture(page, 'back-breadcrumb-recovery', 1280);
});

test('pending repositories stay truthful and make no Lore content requests', async ({
  page,
}) => {
  const contentRequests: string[] = [];
  page.on('request', (request) => {
    if (
      /\/(tree|history|readme|file)(?:\?|$)/.test(
        new URL(request.url()).pathname,
      )
    )
      contentRequests.push(request.url());
  });
  await page.unrouteAll();
  await installAuthenticatedRepositoryRoutes(page, {
    provisioningState: 'pending',
  });
  await openRepository(page);

  await expect(
    page.getByText(
      /Lore content will be available after repository setup is active/i,
    ),
  ).toBeVisible();
  await expect(page.getByText(/provisioned|connected/i)).toHaveCount(0);
  expect(contentRequests).toEqual([]);
  await capture(page, 'pending', 375);
  await capture(page, 'pending', 768);
  await capture(page, 'pending', 1280);
});

test('failed repositories stay truthful and make no Lore content requests', async ({
  page,
}) => {
  const contentRequests: string[] = [];
  page.on('request', (request) => {
    if (
      /\/(tree|history|readme|file)(?:\?|$)/.test(
        new URL(request.url()).pathname,
      )
    )
      contentRequests.push(request.url());
  });
  await page.unrouteAll();
  await installAuthenticatedRepositoryRoutes(page, {
    provisioningState: 'failed',
  });
  await openRepository(page);

  await expect(
    page.getByText(
      /Lore content is unavailable because repository provisioning failed/i,
    ),
  ).toBeVisible();
  await expect(page.getByText(/provisioned|connected/i)).toHaveCount(0);
  expect(contentRequests).toEqual([]);
  await capture(page, 'failed', 375);
  await capture(page, 'failed', 768);
  await capture(page, 'failed', 1280);
});

test('unknown provisioning states stay neutral and make no Lore content requests', async ({
  page,
}) => {
  const contentRequests: string[] = [];
  page.on('request', (request) => {
    if (
      /\/(tree|history|readme|file)(?:\?|$)/.test(
        new URL(request.url()).pathname,
      )
    )
      contentRequests.push(request.url());
  });
  await page.unrouteAll();
  await installAuthenticatedRepositoryRoutes(page, {
    provisioningState: 'stale_state',
  });
  await openRepository(page);

  await expect(
    page.getByText(
      /Lore content will be available after repository setup is active/i,
    ),
  ).toBeVisible();
  await expect(page.getByText(/provisioned|connected/i)).toHaveCount(0);
  expect(contentRequests).toEqual([]);
});

test('opened Markdown displays its full path and keeps file actions inside Code', async ({ page }) => {
  const filename = `VehicleMaterialInterfaceOverrideParameters${'ProgrammaticSurfaceVariant'.repeat(5)}.md`;
  const filePath = `docs/${filename}`;
  const pin = 'a'.repeat(64);
  const content = '# Vehicle material guide\n\nA short description.';
  const api = `**/api/v1/repos/${repositoryId}`;
  await page.route(`${api}/tree**`, (route) => {
    const directory = new URL(route.request().url()).searchParams.get('path');
    return fulfillJson(route, {
      entries: directory === 'docs' ? [{ path: filePath, kind: 'file' }] : rootEntries,
      revision: pin, verified_revision: pin,
    });
  });
  await page.route(`${api}/last-changes**`, route =>
    fulfillJson(route, { revision: pin, changes: [], complete: true }),
  );
  await page.route(`${api}/readme**`, route =>
    fulfillJson(route, { error: 'README not found' }, 404),
  );
  await page.route(`${api}/file**`, route => {
    const params = new URL(route.request().url()).searchParams;
    expect(params.get('path')).toBe(filePath);
    expect(params.get('revision')).toBe(pin);
    return fulfillJson(route, { path: filePath, revision: pin, content, is_binary: false });
  });

  await openRepository(page, 320);
  await page.getByRole('button', { name: 'docs', exact: true }).press('Enter');
  await page.getByRole('button', { name: filename, exact: true }).press('Enter');
  await expect(page.getByRole('heading', { name: 'Vehicle material guide', exact: true })).toBeVisible();
  const metadata = page.getByText(`${filePath} ·`, { exact: false });
  const panel = page.getByRole('region', { name: 'docs', exact: true });
  const source = page.getByRole('button', { name: 'Source', exact: true });
  const raw = page.getByRole('link', { name: 'Raw', exact: true });
  const download = page.getByRole('link', { name: 'Download', exact: true });
  const fileQuery = new URLSearchParams({ path: filePath, revision: pin });
  await expect(raw).toHaveAttribute('href', `/api/v1/repos/${repositoryId}/raw?${fileQuery}`);
  fileQuery.set('download', '1');
  await expect(download).toHaveAttribute('href', `/api/v1/repos/${repositoryId}/raw?${fileQuery}`);
  await page.evaluate(() => document.fonts.ready);

  for (const width of [320, 390, 1440]) {
    await page.setViewportSize({ width, height: 900 });
    const boundary = await panel.boundingBox();
    if (!boundary) throw new Error('Missing file browser bounds');
    for (const control of [metadata, source, raw, download]) {
      const box = await control.boundingBox();
      if (!box) throw new Error('Missing file toolbar control');
      expect(box.x, `left edge at ${width}px`).toBeGreaterThanOrEqual(boundary.x);
      expect(box.x + box.width, `right edge at ${width}px`).toBeLessThanOrEqual(boundary.x + boundary.width + 1);
    }
    expect(await metadata.evaluate(node => node.scrollWidth - node.clientWidth), `visible full path at ${width}px`).toBeLessThanOrEqual(1);
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
  }
  await source.press('Enter');
  await expect(source).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByRole('textbox', { name: 'Go to line' })).toBeVisible();
  await page.getByRole('link', { name: 'Back to directory' }).press('Enter');
  await expect(page.getByRole('button', { name: filename, exact: true })).toBeVisible();
});
