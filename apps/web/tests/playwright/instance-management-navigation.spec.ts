import { expect, type Page, test } from './fixture';

const destinations = [
  ['Instance overview', 'Dashboard', '/admin', 'Instance overview'],
  ['Settings', 'Server settings', '/admin/settings', 'Server settings'],
  ['Instance overview', 'Users', '/admin/users', 'Users'],
  ['Instance overview', 'Access groups', '/admin/access-groups', 'Access groups'],
  ['Instance overview', 'Repositories', '/admin/repositories', 'Repositories'],
  ['CI/CD', 'Instance runners', '/admin/runners', 'Instance runners'],
  ['CI/CD', 'Jobs', '/admin/background-jobs', 'Background jobs'],
  ['Monitoring', 'Stats and usage', '/admin/stats', 'Stats and usage'],
  ['Monitoring', 'Abuse reports', '/admin/repository-reports', 'Abuse reports'],
  ['Settings', 'Preview plugins', '/admin/plugins', 'Preview package catalog'],
  ['Settings', 'System hooks', '/admin/system-hooks', 'System hooks'],
] as const;

async function fixture(page: Page, isAdmin: boolean) {
  await page.route('**/api/v1/auth/me', (route) => route.fulfill({ json: {
    user: { id: '00000000-0000-4000-8000-000000000001', username: 'operator', email: 'operator@example.test', is_admin: isAdmin },
  } }));
  await page.route('**/api/v1/instance', (route) => route.fulfill({ json: {
    name: 'SourceLab', allow_public_registration: true, default_repository_visibility: 'private',
  } }));
  await page.route('**/api/v1/admin/stats', (route) => route.fulfill({ json: {
    sampled_at: '2026-12-11T17:04:00Z', version: 'test', database: { backend: 'sqlite' },
    lore: { status: 'not_configured', version: '' }, resource_usage: null,
    repository_usage: { eligible_count: 0, measured_count: 0, stale_count: 0, top_repositories: [] },
    users: 5, admins: 2, active_admins: 1, suspended_users: 1, teams: 1, access_groups: 4,
    repositories: 10, public_repositories: 3, private_repositories: 7, archived_repositories: 2,
    issues: 25, open_issues: 5, pull_requests: 9, open_pull_requests: 2, active_package_versions: 2, package_payload_bytes: 150,
  } }));
  await page.route('**/api/v1/admin/configuration', (route) => route.fulfill({ json: { revision: 'fixture', settings: [] } }));
  await page.route('**/api/v1/instance/announcements', (route) => route.fulfill({ json: [] }));
  await page.route('**/api/v1/admin/teams**', (route) => route.fulfill({ json: {
    items: [{
      id: '00000000-0000-4000-8000-000000000002', name: 'Build Team', slug: 'build-team',
      active_member_count: 2, active_owner_count: 1, repository_count: 4,
    }],
    next_after: null,
  } }));
  await page.route('**/api/v1/admin/users?*', (route) => route.fulfill({ json: { users: [], total: 0, page: 1, per_page: 25 } }));
  await page.route('**/api/v1/admin/access-groups?*', (route) => route.fulfill({ json: { items: [], next_after: null } }));
  await page.route('**/api/v1/admin/repositories?*', (route) => route.fulfill({ json: { items: [], next_after: null } }));
  await page.route('**/api/v1/admin/ci-shared-runners', (route) => route.fulfill({ json: [] }));
  await page.route('**/api/v1/admin/background-jobs?*', (route) => route.fulfill({ json: { jobs: [], sampled_at: '2026-12-11T17:04:00Z', has_more: false } }));
  await page.route('**/api/v1/admin/repository-reports?*', (route) => route.fulfill({ json: { items: [], next_after: null } }));
  await page.route('**/api/v1/admin/system-hooks', (route) => route.fulfill({ json: { items: [], events: ['release.published'] } }));
  await page.route('**/api/v1/admin/preview-catalog', (route) => route.fulfill({ json: { publishers: [], bundles: [] } }));
}

for (const width of [1440, 390]) {
  test(`instance admin can reach and switch between administration pages at ${width}px`, async ({ page }) => {
    await fixture(page, true);
    await page.setViewportSize({ width, height: 850 });
    await page.emulateMedia({ colorScheme: width === 390 ? 'dark' : 'light' });
    await page.goto('/');
    await page.getByRole('button', { name: 'Account menu for operator' }).click();
    await expect(page.getByRole('menuitem', { name: 'Server settings', exact: true })).toHaveCount(0);
    await page.getByRole('menuitem', { name: 'Administration', exact: true }).click();
    const navigation = page.getByRole('navigation', { name: 'Instance management' });
    await expect(page.getByRole('link', { name: 'View stats and usage', exact: true })).toHaveAttribute('href', '/admin/stats');
    await expect(page.getByText('3 public · 7 private · 2 archived')).toBeVisible();
    await expect(page.getByText('Excludes personal namespaces')).toBeVisible();
    await expect(page.getByText('Unavailable', { exact: true })).toBeVisible();
    for (const [group, label, href, heading] of destinations) {
      if (width < 760) await navigation.getByRole('button', { name: /Admin navigation/ }).click();
      const toggle = navigation.getByRole('button', { name: group, exact: true });
      if (await toggle.getAttribute('aria-expanded') === 'false') await toggle.click();
      const link = navigation.getByRole('link', { name: label, exact: true, includeHidden: true });
      await expect(link).toHaveAttribute('href', href);
      await link.click();
      await expect(page).toHaveURL(new RegExp(`${href}$`));
      await expect(page.getByRole('heading', { level: 1, name: heading, exact: true })).toBeVisible();
      if (width < 760) await expect(navigation.getByRole('button', { name: /Admin navigation/ })).toHaveAttribute('aria-expanded', 'false');
      await expect(navigation.locator('[aria-current=page]')).toHaveText(label);
      await expect(navigation).toHaveCount(1);
      await expect(navigation.locator('[aria-current=page]')).toHaveCount(1);
      if (href === '/admin/settings') {
        await expect(page.getByRole('link', { name: 'Stats and usage', exact: true, includeHidden: true })).toHaveCount(1);
        await expect(page.getByRole('link', { name: 'System hooks', exact: true, includeHidden: true })).toHaveCount(1);
      }
      if (href === '/admin/system-hooks') {
        await expect(page.getByRole('region', { name: 'System hooks', exact: true }).getByRole('textbox', { name: 'Public HTTPS endpoint' })).toBeVisible();
      }
      expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
    }
  });
}

test('ordinary accounts neither see the navigation nor load administrative data', async ({ page }) => {
  const requests: string[] = [];
  page.on('request', (request) => {
    const path = new URL(request.url()).pathname;
    if (path.startsWith('/api/v1/admin/')) requests.push(path);
  });
  await fixture(page, false);
  for (const [, , href] of destinations) {
    await page.goto(href);
    await expect(page.getByRole('alert')).toContainText(/only (an )?instance administrator/i);
    await expect(page.getByRole('navigation', { name: 'Instance management' })).toHaveCount(0);
  }
  expect(requests).toEqual([]);
});

test('settings category links use real sections and only one current link', async ({ page }) => {
  await fixture(page, true);
  const settings = [
    { section: 'instance', key: 'instance.name', label: 'Instance name', type: 'string', value: 'SourceLab' },
    { section: 'authentication', key: 'authentication.allow_public_registration', label: 'Public registration', type: 'boolean', value: true },
    { section: 'repositories', key: 'repositories.default_visibility', label: 'Default visibility', type: 'string', value: 'private' },
  ];
  await page.route('**/api/v1/admin/configuration', (route) => route.fulfill({ json: {
    revision: 'fixture',
    settings: settings.map((item) => ({
      ...item, description: item.label, source: 'toml', editable: true, sensitive: false,
      restart_required: false, restart_pending: false,
    })),
  } }));
  await page.setViewportSize({ width: 1440, height: 850 });
  await page.goto('/admin/settings');
  const nav = page.getByRole('navigation', { name: 'Instance management' });
  await expect(nav.getByRole('link', { name: 'Server settings' })).toHaveAttribute('aria-current', 'page');
  const filter = page.getByRole('searchbox', { name: 'Find a setting' });
  await filter.fill('SourceLab unfindable fixture text');
  const account = nav.getByRole('link', { name: 'Account and access' });
  await account.click();
  await expect(page).toHaveURL(/section=authentication$/);
  await expect(account).toHaveAttribute('aria-current', 'page');
  await expect(filter).toHaveValue('');
  await expect(page.getByRole('checkbox', { name: 'Public registration' })).toBeVisible();
  await expect(nav.locator('[aria-current=page]')).toHaveCount(1);
  await page.goBack();
  await expect(nav.getByRole('link', { name: 'Server settings' })).toHaveAttribute('aria-current', 'page');
  await page.setViewportSize({ width: 390, height: 850 });
  await nav.getByRole('button', { name: /Admin navigation/ }).click();
  await nav.getByRole('link', { name: 'Repository policies' }).click();
  await expect(page).toHaveURL(/section=repositories$/);
  await expect(page.getByRole('textbox', { name: 'Default visibility' })).toBeVisible();
  await expect(nav.getByRole('link', { name: 'Repository policies', includeHidden: true })).toHaveAttribute('aria-current', 'page');
  await expect(nav.getByRole('button', { name: /Admin navigation/ })).toHaveAttribute('aria-expanded', 'false');
});

test('desktop Administration keeps a deep-linked settings selection visible', async ({ page }) => {
  await fixture(page, true);
  await page.setViewportSize({ width: 844, height: 550 });
  await page.emulateMedia({ colorScheme: 'dark' });
  await page.goto('/admin/settings?section=labs');

  const nav = page.getByRole('navigation', { name: 'Instance management' });
  const experiments = nav.getByRole('link', { name: 'Experiments' });
  const settings = nav.getByRole('button', { name: 'Settings', exact: true });
  const overview = nav.getByRole('button', { name: 'Instance overview', exact: true });
  await expect(experiments).toHaveAttribute('aria-current', 'page');
  await expect(experiments).toBeInViewport({ ratio: 1 });
  await expect(experiments).not.toBeFocused();
  expect(await page.evaluate(() => window.scrollY)).toBe(0);

  await page.setViewportSize({ width: 1440, height: 844 });
  await page.emulateMedia({ colorScheme: 'light' });
  await expect(experiments).toBeInViewport({ ratio: 1 });
  await settings.click();
  await expect(settings).toHaveAttribute('aria-expanded', 'false');
  await expect(experiments).toBeHidden();
  await overview.click();
  await nav.getByRole('link', { name: 'Dashboard', exact: true }).click();
  await expect(page).toHaveURL(/\/admin$/);
  await page.getByRole('heading', { level: 1, name: 'Instance overview' }).waitFor();
  await page.goBack();
  await expect(page).toHaveURL(/section=labs$/);
  await expect(experiments).toHaveAttribute('aria-current', 'page');
  await expect(experiments).toBeInViewport({ ratio: 1 });

  await page.setViewportSize({ width: 844, height: 550 });
  await expect(experiments).toBeInViewport({ ratio: 1 });
  await expect(experiments).not.toBeFocused();
  expect(await page.evaluate(() => window.scrollY)).toBe(0);
});

test('team settings expose the canonical Teams section', async ({ page }) => {
  await fixture(page, true);
  await page.route('**/api/v1/admin/configuration', (route) => route.fulfill({ json: {
    revision: 'fixture',
    settings: [{
      section: 'teams', key: 'teams.allow_user_access_group_creation',
      label: 'Allow users to create access groups', type: 'boolean', value: true,
      description: 'Allow eligible team owners to create access groups.',
      source: 'toml', editable: true, sensitive: false, restart_required: false, restart_pending: false,
    }],
  } }));
  await page.goto('/admin/settings');
  const teamSettings = page.getByRole('button', { name: 'Teams', exact: true });
  if (await teamSettings.getAttribute('aria-expanded') === 'false') await teamSettings.click();
  await expect(page.getByRole('checkbox', { name: 'Allow users to create access groups', exact: true })).toBeVisible();
});
for (const [width, height] of [[1440, 1200], [390, 920]] as const) {
  test(`production surface: admin workspace reaches the viewport edge at ${width}×${height} without changing the public footer`, async ({ page }) => {
    await fixture(page, true);
    await page.setViewportSize({ width, height });
    await page.goto('/admin/background-jobs');
    const main = page.getByRole('main');
    const nav = page.getByRole('navigation', { name: 'Instance management' });
    await expect(main.getByRole('heading', { level: 1, name: 'Background jobs' })).toBeVisible();
    await expect(nav).toHaveCount(1);
    await expect(page.getByRole('contentinfo')).toHaveCount(0);
    const bottom = (selector: string) => page.locator(selector).evaluate((element) => element.getBoundingClientRect().bottom);
    expect(await bottom('.admin-workspace')).toBeCloseTo(height, 0);
    if (width > 760) expect(await bottom('.admin-layout > aside')).toBeCloseTo(height, 0);

    await page.setViewportSize({ width, height: 400 });
    await page.goto('/admin/stats');
    const system = main.getByRole('heading', { name: 'System', exact: true });
    await expect(system).toBeVisible();
    await system.scrollIntoViewIfNeeded();
    expect(await page.evaluate(() => scrollY)).toBeGreaterThan(0);
    await expect(system).toBeInViewport();
    await expect(page.getByRole('contentinfo')).toHaveCount(0);

    await page.route('**/api/v1/user/repos', (route) =>
      route.request().method() === 'GET' ? route.fulfill({ json: [] }) : route.fallback());
    await page.goto('/explore');
    await expect(main.getByText('You do not have any repositories yet.')).toBeVisible();
    await expect(page.getByRole('contentinfo')).toContainText('Native + self-managed by design');
  });
}

for (const width of [1440, 390]) {
  test(`production surface: overview links to statistics once and retries a failed snapshot at ${width}px`, async ({ page }) => {
    await fixture(page, true);
    await page.setViewportSize({ width, height: 850 });
    await page.emulateMedia({ colorScheme: width === 390 ? 'dark' : 'light' });
    let failed = false;
    await page.route('**/api/v1/admin/stats', async (route) => {
      if (failed) return route.fallback();
      failed = true;
      await route.fulfill({ status: 503, json: { error: 'Snapshot unavailable' } });
    });
    await page.goto('/admin');
    const dashboard = page.getByRole('region', { name: 'Instance overview' });
    await expect(dashboard.getByRole('alert')).toBeVisible();
    await dashboard.getByRole('button', { name: 'Try again' }).click();
    await expect(dashboard.getByRole('heading', { name: 'Teams' })).toBeVisible();
    await expect(dashboard.locator('a[href="/admin/stats"]')).toHaveCount(1);
    await dashboard.getByRole('link', { name: 'View stats and usage' }).click();
    await expect(page).toHaveURL(/\/admin\/stats$/);
  });
}

for (const width of [1440, 390]) {
  test(`production surface opens the Teams directory from its overview card at ${width}px`, async ({ page }) => {
    await fixture(page, true);
    await page.setViewportSize({ width, height: 850 });
    await page.goto('/admin');
    const dashboard = page.getByRole('region', { name: 'Instance overview' });
    const teams = dashboard.getByRole('link', { name: 'View Teams', exact: true });
    await expect(teams).toHaveAttribute('href', '/admin/teams');
    await teams.click();
    await expect(page).toHaveURL(/\/admin\/teams$/);
    await expect(page.getByRole('heading', { name: 'Teams', level: 1 })).toBeVisible();
    await expect(page.getByRole('heading', { name: 'Build Team', level: 2 })).toBeVisible();
  });
}

test('mobile Administration navigation dismisses without losing keyboard focus', async ({ page }) => {
  await fixture(page, true);
  await page.setViewportSize({ width: 320, height: 760 });
  await page.emulateMedia({ colorScheme: 'dark' });
  await page.goto('/admin/settings?section=labs');

  const nav = page.getByRole('navigation', { name: 'Instance management' });
  const menu = nav.getByRole('button', { name: /Admin navigation/ });
  const overview = nav.getByRole('button', { name: 'Instance overview', exact: true });
  const experiments = nav.getByRole('link', { name: 'Experiments', includeHidden: true });
  await expect(menu).toContainText('Experiments');
  await expect(experiments).toHaveAttribute('aria-current', 'page');
  await expect(menu).toHaveAttribute('aria-expanded', 'false');

  await menu.press('Enter');
  await page.keyboard.press('Tab');
  await expect(overview).toBeFocused();
  await page.keyboard.press('Escape');
  await expect(menu).toHaveAttribute('aria-expanded', 'false');
  await expect(menu).toBeFocused();
  expect(await page.evaluate(() => window.scrollY)).toBe(0);

  await menu.press('Enter');
  await page.getByRole('heading', { level: 1, name: 'Server settings' }).click();
  await expect(menu).toHaveAttribute('aria-expanded', 'false');

  await menu.press('Enter');
  await nav.getByRole('link', { name: 'System hooks', exact: true }).focus();
  await page.keyboard.press('Tab');
  await expect(page.getByRole('link', { name: 'Announcements', exact: true })).toBeFocused();
  await expect(menu).toHaveAttribute('aria-expanded', 'false');

  await menu.press('Enter');
  const general = nav.getByRole('link', { name: 'Server settings', exact: true, includeHidden: true });
  await general.press('Enter');
  await expect(page).toHaveURL(/\/admin\/settings$/);
  await expect(menu).toContainText('Server settings');
  await expect(menu).toHaveAttribute('aria-expanded', 'false');
  await expect(menu).toBeFocused();
  await expect(general).toHaveAttribute('aria-current', 'page');
  await page.goBack();
  await expect(page).toHaveURL(/section=labs$/);
  await expect(menu).toContainText('Experiments');
  await expect(experiments).toHaveAttribute('aria-current', 'page');

  await menu.press('Enter');
  await page.setViewportSize({ width: 844, height: 550 });
  await expect(menu).toBeHidden();
  await expect(experiments).toBeVisible();
  await page.setViewportSize({ width: 390, height: 844 });
  await expect(menu).toHaveAttribute('aria-expanded', 'false');
  await expect(page.getByRole('contentinfo')).toHaveCount(0);
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(390);
});

for (const width of [1440, 390]) {
  test(`overview checks readiness on demand without conflating an unavailable probe with an unhealthy component at ${width}px`, async ({ page }) => {
    await fixture(page, true);
    await page.setViewportSize({ width, height: 850 });
    await page.route('**/api/v1/admin/stats', route => route.fulfill({ status: 503, json: { error: 'unavailable' } }));
    let probes = 0;
    await page.route('**/ready', route => {
      probes += 1;
      if (probes === 2) return route.fulfill({ status: 502, contentType: 'text/html', body: '<h1>Proxy unavailable</h1>' });
      const ok = probes > 2;
      return route.fulfill({ status: ok ? 200 : 503, json: { status: ok ? 'healthy' : 'unhealthy', version: 'test', components: [
        { name: 'database', status: 'ready' }, { name: 'lore', status: ok ? 'ready' : 'not_ready', message: 'private probe diagnostic' },
      ] } });
    });
    await page.goto('/admin');
    await expect(page.getByRole('alert')).toHaveText('Unable to load the instance overview.');
    const panel = page.getByRole('region', { name: 'Service readiness' });
    await expect(panel.getByText('Not checked yet.')).toBeVisible();
    expect(probes).toBe(0);
    await panel.getByRole('button', { name: 'Check readiness' }).click();
    await expect(panel.getByText('Not ready at last check')).toBeVisible();
    await expect(panel.locator('dl > div').filter({ hasText: 'Native Lore server' }).locator('dd')).toHaveText('Not ready');
    await expect(panel.locator('dl > div').filter({ hasText: 'Database' }).locator('dd')).toHaveText('Ready');
    await expect(panel).not.toContainText('private probe diagnostic');
    await panel.getByRole('button', { name: 'Check again' }).click();
    await expect(panel).toContainText('Could not verify readiness.');
    await expect(panel.locator('dl')).toHaveCount(0);
    await panel.getByRole('button', { name: 'Check again' }).click();
    await expect(panel.getByText('Ready at last check')).toBeVisible();
    await expect(panel.locator('time')).toBeVisible();
    expect(probes).toBe(3);
    await page.route('**/api/v1/admin/stats', route => route.fulfill({ status: 403, json: { error: 'Forbidden' } }));
    await page.getByRole('button', { name: 'Try again' }).click();
    await expect(page.getByRole('alert')).toContainText('was denied');
    await expect(panel).toHaveCount(0);
  });
}
