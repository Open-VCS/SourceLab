import { expect, test } from '@playwright/test';

const team = (id: string, name: string) => ({
  id, name, slug: id, active_member_count: 2, active_owner_count: 1, repository_count: 5,
});

for (const width of [1440, 390]) {
  test(`production surface: team directory is searchable and paginated at ${width}px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 850 });
    await page.emulateMedia({ colorScheme: width === 390 ? 'dark' : 'light' });
    await page.route('**/api/v1/auth/me', (route) => route.fulfill({ json: {
      user: { id: '00000000-0000-4000-8000-000000000001', username: 'operator', email: 'operator@example.test', is_admin: true },
    } }));
    await page.route('**/api/v1/instance', (route) => route.fulfill({ json: {
      name: 'SourceLab', allow_public_registration: true, default_repository_visibility: 'private',
    } }));
    await page.route('**/api/v1/admin/teams**', (route) => {
      const query = new URL(route.request().url()).searchParams;
      if (query.get('q') === '🖌'.repeat(128)) return route.fulfill({ json: { items: [team('ink', 'Ink Team')], next_after: null } });
      if (query.get('q') === 'render') return route.fulfill({ json: { items: [team('render', 'Render Team')], next_after: null } });
      if (query.get('after') === 'art') return route.fulfill({ json: { items: [team('render', 'Render Team')], next_after: null } });
      return route.fulfill({ json: { items: [team('art', 'Art Team')], next_after: 'art' } });
    });
    await page.goto('/admin/teams');
    const nav = page.getByRole('navigation', { name: 'Instance management' });
    await expect(nav.getByRole('link', { name: 'Teams', exact: true, includeHidden: true })).toHaveAttribute('aria-current', 'page');
    const directory = page.getByRole('list', { name: 'Instance Teams' });
    await expect(directory.getByRole('heading', { name: 'Art Team' })).toBeVisible();
    await page.getByRole('button', { name: 'Load more Teams' }).click();
    await expect(directory.getByRole('heading', { name: 'Render Team' })).toBeVisible();
    await expect(directory.getByRole('listitem')).toHaveCount(2);
    await expect(page.getByRole('button', { name: 'Load more Teams' })).toHaveCount(0);
    await page.getByRole('searchbox', { name: 'Find a Team' }).fill('render');
    await page.getByRole('button', { name: 'Search', exact: true }).click();
    await expect(directory.getByRole('listitem')).toHaveCount(1);
    await expect(directory.getByRole('heading', { name: 'Render Team' })).toBeVisible();
    const search = page.getByRole('searchbox', { name: 'Find a Team' });
    const submitSearch = page.getByRole('button', { name: 'Search', exact: true });
    await search.fill('🖌'.repeat(129));
    await submitSearch.click();
    await expect(page.getByRole('alert')).toContainText('Enter at most 128 characters');
    await expect(directory.getByRole('heading', { name: 'Render Team' })).toBeVisible();
    await search.fill('🖌'.repeat(128));
    await submitSearch.click();
    await expect(directory.getByRole('heading', { name: 'Ink Team' })).toBeVisible();
    await expect(page.getByRole('alert')).toHaveCount(0);
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
  });
}

test('production surface: an ordinary member cannot request the admin Team directory', async ({ page }) => {
  await page.route('**/api/v1/auth/me', (route) => route.fulfill({ json: {
    user: { id: '00000000-0000-4000-8000-000000000002', username: 'member', email: 'member@example.test', is_admin: false },
  } }));
  let requests = 0;
  await page.route('**/api/v1/admin/teams**', (route) => {
    requests++;
    return route.fulfill({ status: 403 });
  });
  await page.goto('/admin/teams');
  await expect(page.getByRole('alert')).toContainText('Only an instance administrator');
  await expect(page.getByRole('navigation', { name: 'Instance management' })).toHaveCount(0);
  expect(requests).toBe(0);
});

for (const [width, denial] of [[390, 401], [1440, 403]] as const) {
  test(`production surface removes loaded Teams when a page request is denied at ${width}px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 850 });
    await page.route('**/api/v1/auth/me', (route) => route.fulfill({ json: {
      user: { id: '00000000-0000-4000-8000-000000000001', username: 'operator', email: 'operator@example.test', is_admin: true },
    } }));
    await page.route('**/api/v1/instance', (route) => route.fulfill({ json: {
      name: 'SourceLab', allow_public_registration: true, default_repository_visibility: 'private',
    } }));
    let problem: number | undefined;
    const cursors: Array<string | null> = [];
    await page.route('**/api/v1/admin/teams**', (route) => {
      const cursor = new URL(route.request().url()).searchParams.get('after');
      cursors.push(cursor);
      if (problem) return route.fulfill({ status: problem, json: { error: problem === 503 ? 'Service temporarily unavailable' : 'Administration access lost' } });
      return route.fulfill({ json: { items: [team('art', 'Art Team')], next_after: 'art' } });
    });

    await page.goto('/admin/teams');
    const list = page.getByRole('list', { name: 'Instance Teams' });
    const retry = page.getByRole('button', { name: 'Try again' });
    await expect(list.getByRole('heading', { name: 'Art Team' })).toBeVisible();

    problem = 503;
    await page.getByRole('button', { name: 'Load more Teams' }).click();
    await expect(page.getByRole('alert')).toHaveText('Service temporarily unavailable');
    await expect(list.getByRole('heading', { name: 'Art Team' })).toBeVisible();

    problem = denial;
    await retry.click();
    await expect(page.getByRole('alert')).toHaveText('Administration access lost');
    await expect(list).toHaveCount(0);

    problem = undefined;
    await retry.click();
    await expect(list.getByRole('heading', { name: 'Art Team' })).toBeVisible();
    expect(cursors).toEqual([null, 'art', 'art', null]);
  });
}
