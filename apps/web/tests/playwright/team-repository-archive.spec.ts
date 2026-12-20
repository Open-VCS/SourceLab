import { expect, test, type Page } from './fixture';

const user = { id: '00000000-0000-4000-8000-000000001001', username: 'owner', email: 'owner@example.test' };
const team = { id: '00000000-0000-4000-8000-000000001002', name: 'Archive lab', slug: 'archive-lab', created_at: '2026-12-17T00:00:00Z' };
const teamAPI = `**/api/v1/teams/${team.id}`;
const directoryAPI = '**/api/v1/user/work/directory?*';
const dashboard = `/dashboard/directory?view=team&id=${team.id}`;
const profile = `/${team.slug}`;

const repo = (title: string, archived: boolean) => ({
  id: title, title, description: 'Team tool', context: 'Engine project', state: 'private',
  href: `/owner/${title}`, archived,
});
const active = repo('renderer', false);
const recentArchive = repo('old-renderer', true);
const olderArchive = repo('older-renderer', true);

async function stubTeam(page: Page, member = true) {
  await page.route('**/api/v1/auth/me', (route) => route.fulfill({ json: { user } }));
  await page.route(`**/api/v1/team-profiles/${team.slug}?*`, (route) => {
    const publicView = !member || new URL(route.request().url()).searchParams.get('view') === 'public';
    return route.fulfill({ json: {
      name: team.name, slug: team.slug, published: true,
      view: publicView ? 'public' : 'member',
      member_team_id: member ? team.id : undefined,
      repositories: publicView ? [{
        id: '00000000-0000-4000-8000-000000001003', title: 'public-active', href: '/owner/public-active',
      }] : [],
      next_offset: null,
    } });
  });
  await page.route(teamAPI, (route) => member ? route.fulfill({ json: team }) :
    route.fulfill({ status: 404, json: { error: 'Team not found.' } }));
  await page.route(`${teamAPI}/members`, (route) => member ? route.fulfill({ json: [{
    id: '00000000-0000-4000-8000-000000001004', team_id: team.id, user_id: user.id, role: 'owner',
    username: user.username, created_at: team.created_at,
  }] }) : route.fulfill({ status: 404, json: { error: 'Team not found.' } }));
}

for (const [surface, width, url] of [['dashboard', 1440, dashboard], ['member profile', 390, profile]] as const) {
  test(`production surface: ${surface} filters archived Team repositories and retains canonical links`, async ({ page }, info) => {
    test.skip(info.project.name !== 'preview', 'Browser request contract fixture');
    await page.setViewportSize({ width, height: 860 });
    await page.emulateMedia({ colorScheme: width === 390 ? 'dark' : 'light' });
    await stubTeam(page);
    const requests: string[] = [];
    await page.route(directoryAPI, (route) => {
      const request = route.request();
      expect(request.method()).toBe('GET');
      const query = new URL(request.url()).searchParams;
      expect(query.get('view')).toBe('team');
      expect(query.get('id')).toBe(team.id);
      const filter = query.get('archive') ?? 'all';
      const offset = query.get('offset');
      requests.push(`${filter}/${offset}`);
      const items = filter === 'active' ? [active] : filter === 'all' ? [active, recentArchive] :
        offset === '25' ? [olderArchive] : [recentArchive];
      return route.fulfill({ json: { items, next_offset: filter === 'archived' && offset === '0' ? 25 : null, archive_filter: filter } });
    });

    await page.goto(url);
    const region = page.getByRole('region', { name: 'Team repositories', exact: true });
    const selector = region.getByRole('combobox', { name: 'Repository status' });
    await expect(selector).toHaveValue('all');
    await expect(region.getByRole('link', { name: 'renderer', exact: true })).toHaveAttribute('href', active.href);
    const archivedRow = region.getByRole('listitem').filter({ has: page.getByRole('link', { name: recentArchive.title, exact: true }) });
    await expect(archivedRow.getByText('Archived', { exact: true })).toBeVisible();
    await expect(archivedRow.getByText('private', { exact: true })).toBeVisible();

    await selector.selectOption('active');
    await expect(region.getByRole('listitem')).toHaveCount(1);
    await expect(region.getByRole('link', { name: 'renderer', exact: true })).toBeVisible();
    await expect(region.getByRole('link', { name: 'old-renderer', exact: true })).toHaveCount(0);
    await selector.selectOption('archived');
    await expect(region.getByRole('link', { name: 'old-renderer', exact: true })).toHaveAttribute('href', recentArchive.href);
    await expect(region.getByRole('link', { name: 'renderer', exact: true })).toHaveCount(0);
    await region.getByRole('button', { name: 'Load more repositories' }).press('Enter');
    await expect(region.getByRole('listitem')).toHaveCount(2);
    await expect(region.getByRole('link', { name: 'older-renderer', exact: true })).toHaveAttribute('href', olderArchive.href);
    await expect(region.getByRole('button', { name: /archive repository|restore repository/i })).toHaveCount(0);
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
    expect(requests).toEqual(['all/0', 'active/0', 'archived/0', 'archived/25']);
  });
}

test('production surface: Team repository filtering does not broaden discovery or public views', async ({ page }, info) => {
  test.skip(info.project.name !== 'preview', 'Browser request contract fixture');
  await stubTeam(page, false);
  let calls = 0;
  await page.route(directoryAPI, (route) => {
    calls++;
    return route.fulfill({ json: { items: [], next_offset: null, archive_filter: 'all' } });
  });
  await page.goto(profile);
  await expect(page.getByRole('heading', { name: 'Public repositories' })).toBeVisible();
  await expect(page.getByRole('link', { name: 'public-active' })).toHaveAttribute('href', '/owner/public-active');
  await expect(page.getByRole('combobox', { name: 'Repository status' })).toHaveCount(0);
  await page.goto(dashboard);
  await expect(page.getByRole('alert')).toHaveText('Team not found.');
  await expect(page.getByRole('region', { name: 'Team repositories', exact: true })).toHaveCount(0);
  expect(calls).toBe(0);
});

test('production surface: an older Team directory shows existing results without unsupported controls', async ({ page }, info) => {
  test.skip(info.project.name !== 'preview', 'Browser request contract fixture');
  await stubTeam(page);
  await page.route(directoryAPI, (route) => route.fulfill({
    json: { items: [{ ...recentArchive, archived: undefined }], next_offset: null },
  }));
  await page.goto(profile);
  const region = page.getByRole('region', { name: 'Team repositories', exact: true });
  await expect(region.getByRole('link', { name: recentArchive.title })).toHaveAttribute('href', recentArchive.href);
  await expect(region.getByRole('combobox', { name: 'Repository status' })).toHaveCount(0);
  await expect(region.getByText('Archived', { exact: true })).toHaveCount(0);
});

test('production surface: a revoked Team grant clears the previously loaded archived results', async ({ page }, info) => {
  test.skip(info.project.name !== 'preview', 'Browser request contract fixture');
  await stubTeam(page);
  let revoked = false;
  const requests: string[] = [];
  await page.route(directoryAPI, (route) => {
    const query = new URL(route.request().url()).searchParams;
    const filter = query.get('archive') ?? 'all';
    requests.push(`${filter}/${query.get('offset')}`);
    return route.fulfill({ json: {
      items: revoked ? [] : [recentArchive], next_offset: revoked ? null : 25, archive_filter: filter,
    } });
  });
  await page.goto(dashboard);
  const region = page.getByRole('region', { name: 'Team repositories', exact: true });
  const selector = region.getByRole('combobox', { name: 'Repository status' });
  await selector.selectOption('archived');
  await expect.poll(() => requests).toEqual(['all/0', 'archived/0']);
  await expect(region.getByRole('link', { name: recentArchive.title })).toBeVisible();
  revoked = true;
  await region.getByRole('button', { name: 'Load more repositories' }).click();
  await expect(region.getByRole('status')).toHaveText('No archived repositories to show in this team.');
  await expect(region.getByRole('link', { name: recentArchive.title })).toHaveCount(0);
  expect(requests).toEqual(['all/0', 'archived/0', 'archived/25', 'archived/0']);
});
