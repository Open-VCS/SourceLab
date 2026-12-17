import { expect, type Page, test } from './fixture';

const repoId = '00000000-0000-4000-8000-000000000040';
const path = '/river/renderer';
const user = { id: '00000000-0000-4000-8000-000000000042', username: 'river', email: 'river@example.test' };
const repo = {
  id: repoId, project_id: '00000000-0000-4000-8000-000000000041',
  owner: 'river', slug: 'renderer', description: 'Pull request tabs',
  visibility: 'public', archived: false, issues_enabled: true, pulls_enabled: true,
  provisioning_state: 'active', lore_remote_name: 'river/renderer', lore_remote_url: null,
  created_at: '2026-12-01T00:00:00Z',
};
const pull = (id: string, title: string, state: string, draft = false) => ({
  id, title, state, draft, href: `/dashboard/pulls/${id}`, source_branch: 'feature', target_branch: 'main',
  updated_at: '2026-12-01T00:00:00Z',
});

async function mockRepository(page: Page, canWrite: boolean) {
  await page.route('**/api/v1/auth/me', route => route.fulfill({ json: { user } }));
  await page.route(`**/api/v1/repos/by-path${path}`, route => route.fulfill({ json: repo }));
  await page.route(`**/api/v1/repos/${repoId}/permissions`, route => route.fulfill({ json: {
    can_view: true, can_write: canWrite, can_admin: false, can_create_issue: false,
    archived: false, issues_enabled: true, pulls_enabled: true,
  } }));
}

for (const width of [1440, 390]) {
  test(`repository pull requests filter by status, including drafts, at ${width}px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 850 });
    await mockRepository(page, width > 400);
    await page.route(`**/api/v1/repos/${repoId}/branches`, route => route.fulfill({ json: { branches: [
      { id: 'main', name: 'main', category: '', revision: 'a'.repeat(64), current: true },
      { id: 'feature', name: 'feature', category: '', revision: 'b'.repeat(64), current: false },
    ] } }));
    await page.route(`**/api/v1/repos/${repoId}/pulls?*`, route => {
      const query = new URL(route.request().url()).searchParams;
      expect(route.request().method()).toBe('GET');
      const state = query.get('state');
      const number = Number(query.get('page'));
      expect(query.has('offset')).toBe(false);
      if (state === 'open') return route.fulfill({ json: {
        items: number === 1
          ? [{ ...pull('open', 'Open revision', 'open'), number: 1 }, pull('draft', 'Draft revision', 'open', true)]
          : number === 2 ? [pull('next', 'Next open revision', 'open')] : [],
        total: 3, page: number, per_page: 2, total_pages: 2,
      } });
      expect(number).toBe(1);
      expect(state).toBe('closed');
      return route.fulfill({ json: { items: [
        { ...pull('merged', 'Merged revision', 'merged'), number: 2 }, pull('closed', 'Closed without merging', 'closed'),
      ], total: 2, page: 1, per_page: 2, total_pages: 1 } });
    });

    await page.goto(`${path}?view=pulls`);
    const tabs = page.getByRole('navigation', { name: 'Pull request status' });
    const open = tabs.getByRole('link', { name: 'Open', exact: true });
    await expect(tabs.getByRole('link')).toHaveCount(2);
    await expect(tabs.getByRole('link', { name: 'Merged', exact: true })).toHaveCount(0);
    const closed = tabs.getByRole('link', { name: 'Closed', exact: true });
    await expect(open).toHaveAttribute('aria-current', 'page');
    await expect(page.getByRole('link', { name: 'Open revision', exact: true })).toBeVisible();
    await expect(page.getByRole('listitem').filter({ hasText: 'Open revision' }).getByText('#1', { exact: true })).toBeVisible();
    await expect(page.getByRole('listitem').filter({ hasText: 'Draft revision' })).toContainText('Draft');
    const create = page.getByRole('link', { name: 'New pull request' });
    if (width > 400) await expect(create).toHaveAttribute('href', `${path}/pulls/new`);
    else await expect(create).toHaveCount(0);
    const pager = page.getByRole('navigation', { name: 'Pull request pages' });
    const secondPage = pager.getByRole('link', { name: 'Page 2', exact: true });
    await expect(pager.getByRole('link', { name: 'Page 1', exact: true })).toHaveAttribute('aria-current', 'page');
    await expect(secondPage).toHaveAttribute('href', `${path}?view=pulls&page=2`);
    await secondPage.press('Enter');
    await expect(page).toHaveURL(/view=pulls&page=2$/);
    await expect(secondPage).toHaveAttribute('aria-current', 'page');
    await expect(secondPage).toBeFocused();
    await expect(page.getByRole('link', { name: 'Next open revision' })).toBeVisible();
    await expect(page.getByRole('link', { name: 'Open revision', exact: true })).toHaveCount(0);
    await page.reload();
    await expect(secondPage).toHaveAttribute('aria-current', 'page');
    await expect(page.getByRole('link', { name: 'Next open revision' })).toBeVisible();
    await page.goto(`${path}?view=pulls&page=500`);
    await expect(page).toHaveURL(/view=pulls&page=2$/);

    await expect(page.getByRole('link', { name: 'Merged revision' })).toHaveCount(0);
    await closed.press('Enter');
    await expect(page).toHaveURL(/view=pulls&state=closed$/);
    await expect(closed).toHaveAttribute('aria-current', 'page');
    await expect(page.getByRole('link', { name: 'Closed without merging' })).toBeVisible();
    const mergedRow = page.getByRole('listitem').filter({ hasText: 'Merged revision' });
    await expect(mergedRow.getByText('merged', { exact: true })).toBeVisible();
    await expect(mergedRow.getByText('#2', { exact: true })).toBeVisible();
    await expect(closed).toBeFocused();
    await page.keyboard.press('Tab');
    const mergedLink = mergedRow.getByRole('link', { name: 'Merged revision' });
    await expect(mergedLink).toBeFocused();
    await expect(mergedLink).toHaveAttribute('href', `${path}/pulls/merged`);
    await expect(mergedRow.getByText('feature', { exact: true })).toBeVisible();
    await expect(mergedRow.getByText('main', { exact: true })).toBeVisible();
    for (const viewport of [width, 320]) {
      await page.setViewportSize({ width: viewport, height: 850 });
      await page.emulateMedia({ colorScheme: width === 390 ? 'dark' : 'light' });
      expect(await mergedLink.evaluate((link) => link.getBoundingClientRect().height)).toBeGreaterThanOrEqual(viewport < 640 ? 44 : 32);
      expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(viewport);
    }
    await page.setViewportSize({ width, height: 850 });
    await expect(page.getByRole('link', { name: 'Draft revision' })).toHaveCount(0);
    await expect(page.getByRole('link', { name: 'Open revision', exact: true })).toHaveCount(0);
    await expect(pager).toHaveCount(0);

    await page.reload();
    await expect(closed).toHaveAttribute('aria-current', 'page');
    await expect(page.getByRole('link', { name: 'Merged revision' })).toBeVisible();
    await page.goBack();
    await expect(open).toHaveAttribute('aria-current', 'page');
    await expect(page.getByRole('link', { name: 'Next open revision', exact: true })).toBeVisible();
    await page.goto(`${path}?view=pulls&state=merged`);
    await expect(closed).toHaveAttribute('aria-current', 'page');
    await expect(page.getByRole('link', { name: 'Merged revision' })).toBeVisible();
    if (width < 400) expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
  });
}

test('repository list → Changes keeps nested paths, binary labels and counts on one line', async ({ page }) => {
  await mockRepository(page, true);
  const item = pull('00000000-0000-4000-8000-000000000064', 'Update the build and docs', 'open');
  const work = `**/api/v1/user/work/pulls/${item.id}`;
  const base = 'a'.repeat(64);
  const head = 'b'.repeat(64);
  const workflow = '.github/workflows/shared-runner-kubernetes.yml';
  const image = 'Docs/assets/readme/dashboard.png';
  const files = [
    { path: workflow, action: 'keep', binary: false, additions: 5, deletions: 0, patch: `+${'x'.repeat(256)}` },
    { path: image, action: 'delete', binary: true, additions: 0, deletions: 0, patch: 'Binary files differ' },
    ...Array.from({ length: 8 }, (_, depth) => ({
      path: `Docs/${'nested/'.repeat(depth)}a-very-long-name-that-will-require-truncation.cpp`,
      action: 'keep', binary: false, additions: 120, deletions: 110, patch: '+new\n-old',
    })),
  ];
  await page.route(`**/api/v1/repos/${repoId}/pulls?*`, route => route.fulfill({ json: { items: [item], total: 1, page: 1, per_page: 20, total_pages: 1 } }));
  await page.route(work, route => route.fulfill({ json: {
    ...item, kind: 'pull', description: '', repository: 'river/renderer', repository_id: repoId, repository_href: path,
    occurred_at: repo.created_at, can_manage_people: false, assignees: [], reviewers: [], base_revision: base, head_revision: head,
  } }));
  await page.route(`${work}/discussion?*`, route => route.fulfill({ json: {
    can_comment: true, can_review: true, items: [], next_offset: null, summary: { approved: 0, changes_requested: 0 },
  } }));
  await page.route(`${work}/reviewed-files**`, route => route.fulfill({ json: { reviewed: [], can_mark: true } }));
  await page.route(`${work}/review-drafts**`, route => route.fulfill({ json: { items: [], can_save: true, can_comment: true, can_review: true } }));
  await page.route('**/api/v1/user/work/todos/status?*', route => route.fulfill({ json: { saved: false } }));
  await page.route(`**/api/v1/repos/${repoId}/compare?*`, route => route.fulfill({ json: {
    base, head, files, files_changed: files.length, additions: 965, deletions: 880,
  } }));

  // Load the repository browser's stylesheet first, as in a client-side navigation.
  await page.goto(`${path}?view=pulls`);
  await page.getByRole('link', { name: item.title }).click();
  await page.getByRole('button', { name: 'Changes', exact: true }).click();
  const tree = page.getByRole('navigation', { name: 'Changed files' });
  const binary = tree.getByRole('link', { name: /deleted: dashboard.png binary/i });
  await expect(binary).toHaveAttribute('title', image);
  await expect(tree.getByRole('button', { name: `Reviewed: ${workflow}` })).toBeVisible();
  await expect(page.getByRole('complementary', { name: 'Inline review' })).toBeVisible();
  await page.evaluate(() => document.fonts.ready);
  for (const [width, colorScheme] of [[390, 'dark'], [500, 'light'], [1200, 'light'], [1440, 'dark']] as const) {
    await page.setViewportSize({ width, height: 900 });
    await page.emulateMedia({ colorScheme });
    const rows = await tree.getByRole('link').evaluateAll(links => links.map(link => {
      const name = link.querySelector('.entry-name');
      const metrics = link.querySelector('.metrics');
      if (!name || !metrics) throw Error('Missing filename or change summary');
      return [link.clientHeight, name.clientWidth, metrics.clientHeight, link.scrollWidth - link.clientWidth];
    }));
    expect(rows).toHaveLength(files.length);
    for (const [height, nameWidth, metricsHeight, overflow] of rows) {
      expect(height).toBeLessThanOrEqual(44);
      expect(nameWidth).toBeGreaterThan(50);
      expect(metricsHeight).toBeLessThan(22);
      expect(overflow).toBeLessThanOrEqual(1);
    }
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
    const code = page.getByRole('region', { name: workflow }).locator('.diff-body');
    expect(await code.evaluate(element => { element.scrollLeft = 80; return element.scrollLeft; })).toBeGreaterThan(0);
  }
  const folder = tree.locator('summary', { hasText: 'assets/readme' });
  await folder.press('Enter');
  await expect(binary).toBeHidden();
  await folder.press('Enter');
  await binary.press('Enter');
  await expect(page.getByRole('region', { name: image })).toBeInViewport();
});
