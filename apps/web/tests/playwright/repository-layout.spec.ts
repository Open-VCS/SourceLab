import { expect, type Page, test } from './fixture';

const repoId = '00000000-0000-4000-8000-000000000040';
const repositoryPath = '/river/renderer';
const repo = {
  id: repoId, project_id: '00000000-0000-4000-8000-000000000041',
  owner: 'river', slug: 'renderer', description: 'Layout fixture',
  visibility: 'private', archived: false, issues_enabled: true, pulls_enabled: true,
  provisioning_state: 'active', lore_remote_name: 'river/renderer', lore_remote_url: null,
  created_at: '2026-12-01T00:00:00Z',
};

const user = { id: '00000000-0000-4000-8000-000000000042', username: repo.owner, email: 'river@example.test' };

async function mockRepositoryLayout(page: Page) {
  const requests = { repo: 0, permissions: 0 };
  await page.route('**/api/v1/auth/me', (route) => route.fulfill({ json: { user } }));
  await page.route('**/api/v1/instance', (route) => route.fulfill({ json: {
    name: 'SourceLab', allow_public_registration: true, default_repository_visibility: 'private',
  } }));
  await page.route('**/api/v1/user/work/recent', (route) => route.fulfill({ status: 204 }));
  await page.route(`**/api/v1/repos/by-path${repositoryPath}`, (route) => {
    requests.repo++;
    return route.fulfill({ json: repo });
  });
  await page.route(`**/api/v1/repos/${repoId}/permissions`, (route) => {
    requests.permissions++;
    return route.fulfill({ json: {
      can_view: true, can_write: true, can_admin: true, can_create_issue: true,
      archived: false, issues_enabled: true, pulls_enabled: true,
    } });
  });
  await page.route(`**/api/v1/repos/${repoId}/open-counts`, (route) => route.fulfill({ json: {
    open_issues: 19, open_pull_requests: 1,
  } }));
  await page.route(`**/api/v1/repos/${repoId}/branch-catalog*`, (route) => route.fulfill({ json: {
    branches: [], default_id: '', can_publish: false,
  } }));
  await page.route(`**/api/v1/repos/${repoId}/history*`, (route) => route.fulfill({ json: {
    entries: [], has_more: false, total: 0,
  } }));
  await page.route(`**/api/v1/repos/${repoId}/readme*`, (route) => route.fulfill({ status: 404, json: { error: 'README not found' } }));
  await page.route(`**/api/v1/repos/${repoId}/tree*`, (route) => route.fulfill({ json: { entries: [], revision: 'aaaa' } }));
  await page.route(`**/api/v1/repos/${repoId}/branches`, (route) => route.fulfill({ json: { branches: [] } }));
  let starred = false;
  await page.route(`**/api/v1/user/work/stars/${repoId}`, route => {
    starred = route.request().method() === 'PUT';
    return route.fulfill({ status: 204 });
  });
  await page.route(`**/api/v1/repos/${repoId}/star`, route => route.fulfill({ json: { starred, count: Number(starred) } }));
  await page.route(`**/api/v1/repos/${repoId}/watch`, route => {
    const watching = route.request().method() === 'PUT';
    return route.fulfill({ json: { watching, count: Number(watching) } });
  });
  await page.route(`**/api/v1/repos/${repoId}/issues*`, (route) => route.fulfill({ json: {
    items: [], total: 0, page: 1, per_page: 20, total_pages: 1,
  } }));
  await page.route(`**/api/v1/repos/${repoId}/pulls*`, (route) => route.fulfill({ json: { items: [], total: 0, page: 1, per_page: 20, total_pages: 0 } }));
  await page.route(`**/api/v1/repos/${repoId}/labels*`, (route) => route.fulfill({ json: [] }));
  await page.route(`**/api/v1/repos/${repoId}/milestones*`, (route) => route.fulfill({ json: [] }));

  return requests;
}

test('production surface keeps one repository layout through Issues, Branches and pull requests', async ({ page }) => {
  const requests = await mockRepositoryLayout(page);
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto(repositoryPath);
  const nav = page.getByRole('navigation', { name: 'Repository navigation' });
  await expect(nav.getByRole('button', { name: 'Settings' })).toBeVisible();
  await expect(nav.getByRole('link', { name: 'Issues' })).toHaveAccessibleDescription('19 open issues');
  await expect(nav.getByRole('link', { name: 'Pull requests' })).toHaveAccessibleDescription('1 open pull request');
  const workspace = page.locator('.repository-workspace');
  await page.getByRole('button', {name:'Star repository', exact:true}).click();
  await expect(page.locator('.star-count')).toHaveText('1');
  await expect(page.locator('.star-count')).toHaveAttribute('data-change','increase');
  await page.getByRole('button', {name:'Watch',exact:true}).click();
  await expect(page.locator('.watch-count')).toHaveText('1 watcher');
  await expect(page.locator('.watch-count')).toHaveAttribute('data-change','increase');
  await expect(page.locator('.repository-sidebar')).toHaveCSS('margin-left','0px');
  if (process.env.SOURCELAB_DASHBOARD_CAPTURE) await page.screenshot({path:process.env.SOURCELAB_DASHBOARD_CAPTURE+'/repository.png'});
  const desktopBounds = await workspace.boundingBox();
  expect(desktopBounds?.x).toBeLessThan(200);
  expect(desktopBounds?.width).toBeGreaterThan(1150);
  await nav.evaluate((element) => { element.dataset.layoutTest = 'persistent'; });

  for (const [label, heading] of [['Issues', 'Issues'], ['Branches', 'Branches'], ['Pull requests', 'Pull requests']]) {
    await nav.getByRole('link', { name: label, exact: true }).click();
    await expect(page.getByRole('heading', { name: heading, exact: true })).toBeVisible();
    await expect(nav).toHaveAttribute('data-layout-test', 'persistent');
    await expect(nav.getByRole('link', { name: label, exact: true })).toHaveAttribute('aria-current', 'page');
    await expect(page.getByRole('navigation', { name: 'Breadcrumb' })).toHaveCount(1);
    expect((await workspace.boundingBox())?.x).toBe(desktopBounds?.x);
  }
  expect(requests.repo).toBe(1);
  expect(requests.permissions).toBe(1);

  const collapse = page.getByRole('button', { name: 'Collapse repository sidebar' });
  const expand = page.getByRole('button', { name: 'Expand repository sidebar' });
  await collapse.click();
  await expect(expand).toBeFocused();
  await expect(nav.getByRole('link', { name: 'Pull requests' })).toBeHidden();
  await expect(nav.getByRole('button', { name: 'Code navigation' })).toHaveAttribute('title', 'Code');
  await expect(nav.getByRole('button', { name: 'Code navigation' })).toHaveAccessibleDescription('1 open pull request');
  await expect(nav.getByRole('button', { name: 'Plan' })).toHaveAccessibleDescription('19 open issues');
  await expect(nav.getByRole('button', { name: 'Code navigation' })).toHaveClass(/repo-tab--active/);
  await expect(page.locator('.repository-sidebar')).toHaveCSS('width', '44px');
  expect((await workspace.boundingBox())?.width).toBeGreaterThan((desktopBounds?.width ?? 0) + 70);

  const code = nav.getByRole('button', { name: 'Code navigation' });
  const settings = nav.getByRole('button', { name: 'Settings' });
  const plan = nav.getByRole('button', { name: 'Plan' });
  const sidebar = page.locator('.repository-sidebar');
  await page.reload();
  await expect(expand).toBeVisible();
  await settings.press('Enter');
  await expect(expand).toBeVisible();
  await expect(sidebar).toHaveCSS('width', '44px');
  await expect(settings).toHaveAttribute('aria-expanded', 'true');
  await expect(nav.getByRole('link', { name: 'General', exact: true })).toBeFocused();
  await expect(nav.getByRole('link', { name: 'Collaborators' })).toHaveAttribute('href', `${repositoryPath}/settings/access`);
  if (process.env.SOURCELAB_DASHBOARD_CAPTURE) await page.screenshot({path:process.env.SOURCELAB_DASHBOARD_CAPTURE+'/collapsed.png'});
  await page.keyboard.press('Escape');
  await expect(settings).toBeFocused();
  await expect(settings).toHaveAttribute('aria-expanded', 'false');

  await plan.press('Enter');
  await expect(plan).toHaveAttribute('aria-expanded', 'true');
  await code.click();
  await expect(plan).toHaveAttribute('aria-expanded', 'false');
  await expect(code).toHaveAttribute('aria-expanded', 'true');
  await expect(nav.getByRole('link', { name: 'Branches', exact: true })).toBeVisible();
  await workspace.click({ position: { x: 600, y: 15 } });
  await expect(code).toHaveAttribute('aria-expanded', 'false');
  await expect(expand).toBeVisible();

  await plan.press('Enter');
  await nav.getByRole('link', { name: 'Issues', exact: true }).click();
  await expect(page.getByRole('heading', { name: 'Issues', exact: true })).toBeVisible();
  await expect(plan).toHaveClass(/repo-tab--active/);
  await expect(plan).toHaveAttribute('aria-expanded', 'false');
  await expect(sidebar).toHaveCSS('width', '44px');
  await expect(expand).toBeVisible();

  await page.setViewportSize({ width: 390, height: 844 });
  const mobileMenu = page.getByRole('button', { name: /^Repository menu, current section:/ });
  await expect(mobileMenu).toHaveAccessibleName('Repository menu, current section: Issues');
  await expect(mobileMenu).toHaveAttribute('aria-expanded', 'false');
  await expect(nav).toBeHidden();
  await expect(expand).toBeHidden();
  expect((await workspace.boundingBox())?.y).toBeLessThan(180);

  await mobileMenu.press('Enter');
  await expect(mobileMenu).toHaveAttribute('aria-expanded', 'true');
  await page.keyboard.press('Tab');
  await expect(plan).toBeFocused();
  await page.keyboard.press('Escape');
  await expect(mobileMenu).toBeFocused();
  await expect(nav).toBeHidden();

  await mobileMenu.click();
  await expect(nav.getByRole('link', { name: 'Issues', exact: true })).toHaveAttribute('aria-current', 'page');
  await nav.getByRole('link', { name: 'Branches', exact: true }).click();
  await expect(page.getByRole('heading', { name: 'Branches', exact: true })).toBeVisible();
  await expect(mobileMenu).toHaveAccessibleName('Repository menu, current section: Branches');
  await expect(nav).toBeHidden();
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(390);

  await page.setViewportSize({ width: 320, height: 720 });
  await mobileMenu.click();
  await settings.click();
  await expect(settings).toHaveAttribute('aria-expanded', 'true');
  await expect(nav.getByRole('link', { name: 'General', exact: true })).toBeVisible();
  await expect(nav.getByRole('link', { name: 'Pipelines', exact: true })).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(320);

  await page.setViewportSize({ width: 1440, height: 900 });
  await expect(expand).toBeVisible();
  await expect(mobileMenu).toBeHidden();
  await expect(sidebar).toHaveCSS('width', '44px');
  await expand.click();
  await expect(collapse).toBeVisible();
});

test('deep-linked settings stay in view inside the repository sidebar without scrolling the page', async ({ page }) => {
  await mockRepositoryLayout(page);
  await page.route(`**/api/v1/repos/${repoId}/settings*`, (route) => route.fulfill({ json: {
    repository: repo, owner: user,
    collaborators: [], default_branch_supported: false,
    storage: { storage_bytes: 0, revision_count: 0, latest_revision: '', stats_available: false },
  } }));

  await page.setViewportSize({ width: 1440, height: 844 });
  await page.goto(`${repositoryPath}/settings/labels`);
  await expect(page.getByRole('heading', { name: 'Label settings' })).toBeVisible();
  const nav = page.getByRole('navigation', { name: 'Repository navigation' });
  const labels = nav.getByRole('link', { name: 'Labels', exact: true });
  await expect(labels).toHaveAttribute('aria-current', 'page');
  await expect(labels).toBeInViewport({ ratio: 1 });
  await expect(labels).not.toBeFocused();
  expect(await page.evaluate(() => window.scrollY)).toBe(0);

  await page.setViewportSize({ width: 844, height: 550 });
  await expect(labels).toBeInViewport({ ratio: 1 });
  await nav.getByRole('link', { name: 'General', exact: true }).click();
  await expect(page.getByRole('heading', { name: 'General settings' })).toBeVisible();
  await page.goBack();
  await expect(labels).toHaveAttribute('aria-current', 'page');
  await expect(labels).toBeInViewport({ ratio: 1 });

  await page.getByRole('button', { name: 'Collapse repository sidebar' }).click();
  await page.getByRole('button', { name: 'Expand repository sidebar' }).click();
  await expect(labels).toBeInViewport({ ratio: 1 });
  await expect(page.getByRole('button', { name: 'Collapse repository sidebar' })).toBeFocused();

  await page.setViewportSize({ width: 390, height: 844 });
  const menu = page.getByRole('button', { name: 'Repository menu, current section: Settings / Labels' });
  await expect(nav).toBeHidden();
  await menu.press('Enter');
  await expect(labels).toHaveAttribute('aria-current', 'page');
  await page.keyboard.press('Escape');
  await expect(menu).toBeFocused();
  await expect(nav).toBeHidden();
  await page.setViewportSize({ width: 1440, height: 844 });
  await expect(labels).toBeInViewport({ ratio: 1 });
});

test('repository menu opening at the mobile breakpoint survives the native media change', async ({ page }) => {
  await mockRepositoryLayout(page);
  await page.setViewportSize({ width: 844, height: 550 });
  await page.goto(`${repositoryPath}/issues`);

  const nav = page.getByRole('navigation', { name: 'Repository navigation', includeHidden: true });
  const menu = page.getByRole('button', { name: /^Repository menu/, includeHidden: true });
  await expect(nav.getByRole('link', { name: 'Issues', exact: true })).toHaveAttribute('aria-current', 'page');

  // Activate the real disclosure during the browser's resize event. CSS
  // already shows it, but the media-query change listener has not run yet.
  const events = await page.evaluateHandle(() => {
    const sequence: string[] = [];
    const viewport = window.matchMedia('(max-width: 840px)');
    viewport.addEventListener('change', () => sequence.push('media change'), { once: true });
    window.addEventListener('resize', () => {
      document.querySelector<HTMLButtonElement>('.mobile-navigation-toggle')?.click();
      sequence.push('activate');
    }, { once: true });
    return sequence;
  });
  await page.setViewportSize({ width: 390, height: 844 });
  await expect.poll(() => events.jsonValue()).toEqual(['activate', 'media change']);
  await expect(menu).toHaveAttribute('aria-expanded', 'true');
  await expect(nav).toBeVisible();

  await page.setViewportSize({ width: 844, height: 550 });
  await expect(menu).toBeHidden();
  await expect(menu).toHaveAttribute('aria-expanded', 'false');

  await page.setViewportSize({ width: 390, height: 844 });
  await expect(menu).toBeVisible();
  await expect(nav).toBeHidden();
  await menu.press('Enter');
  await expect(nav).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(menu).toBeFocused();
  await expect(nav).toBeHidden();
});
