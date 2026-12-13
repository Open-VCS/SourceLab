import { expect, test } from '@playwright/test';

const teamID = '40000000-0000-4000-8000-000000000001';
const otherTeamID = '40000000-0000-4000-8000-000000000002';
const cursor = 'page-two';
const teams = [teamID, otherTeamID].map((id, index) => ({
  id, name: 'Tools', slug: index === 0 ? 'tools' : 'tools-alt',
  active_member_count: 2, active_owner_count: 1, repository_count: 2,
}));
const repo = (id: string, slug: string) => ({
  id, slug, owner: 'operator', team: 'Tools', project: 'Engine', visibility: 'private', state: 'active', archived: false,
});
const first = repo('40000000-0000-4000-8000-000000000003', 'private-engine');
const next = repo('40000000-0000-4000-8000-000000000004', 'private-plugin');
const other = repo('40000000-0000-4000-8000-000000000005', 'private-sibling');

for (const width of [390, 1440]) {
  test(`production surface scopes the repository inventory to an exact Team at ${width}px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 860 });
    await page.route('**/api/v1/auth/me', (route) => route.fulfill({ json: {
      user: { id: otherTeamID, username: 'operator', email: 'operator@example.test', is_admin: true },
    } }));
    await page.route('**/api/v1/instance', (route) => route.fulfill({ json: { name: 'SourceLab' } }));
    await page.route('**/api/v1/admin/teams**', (route) => route.fulfill({ json: { items: teams, next_after: null } }));
    const filters: Array<Record<string, string>> = [];
    await page.route('**/api/v1/admin/repositories**', (route) => {
      const query = new URL(route.request().url()).searchParams;
      filters.push(Object.fromEntries(query));
      if (!query.has('team_id')) return route.fulfill({ json: { items: [first, other], next_after: null } });
      if (query.get('team_id') !== teamID) return route.fulfill({ json: { items: [other], next_after: null } });
      if (query.get('after') === cursor) return route.fulfill({ json: { items: [next], next_after: null } });
      return route.fulfill({ json: { items: [first], next_after: cursor } });
    });
    await page.goto('/admin/teams');
    await page.getByRole('link', { name: 'View repositories for Tools (tools)', exact: true }).click();
    await expect(page).toHaveURL(new RegExp(`/admin/repositories\\?team_id=${teamID}$`));
    await expect(page.getByRole('heading', { name: first.slug, exact: true })).toBeVisible();
    await expect(page.getByRole('heading', { name: other.slug, exact: true })).toHaveCount(0);
    await page.getByLabel('Visibility').selectOption('private');
    await page.getByRole('button', { name: 'Filter repositories' }).click();
    await page.getByRole('button', { name: 'Load more repositories' }).click();
    await expect(page.getByRole('heading', { name: next.slug, exact: true })).toBeVisible();
    expect(filters.at(-1)).toMatchObject({ team_id: teamID, visibility: 'private', after: cursor });
    await page.getByRole('link', { name: 'Clear Team filter' }).click();
    await expect(page).toHaveURL(/\/admin\/repositories$/);
    await expect(page.getByRole('heading', { name: other.slug, exact: true })).toBeVisible();
    expect(filters.at(-1)).toEqual({ visibility: 'private' });
  });
}

for (const [width, denied] of [[390, 401], [1440, 403]] as const) {
  test(`production surface clears the inventory when access ends at ${width}px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 860 });
    await page.emulateMedia({ colorScheme: width === 390 ? 'dark' : 'light' });
    await page.route('**/api/v1/auth/me', (route) => route.fulfill({ json: {
      user: { id: otherTeamID, username: 'operator', email: 'operator@example.test', is_admin: true },
    } }));
    await page.route('**/api/v1/instance', (route) => route.fulfill({ json: { name: 'SourceLab' } }));
    let failure = 0;
    const readCursors: Array<string | null> = [];
    await page.route('**/api/v1/admin/repositories**', (route) => {
      if (route.request().method() === 'PUT') return route.fulfill({ status: denied, json: { error: 'Administration access lost' } });
      const query = new URL(route.request().url()).searchParams;
      expect(query.get('team_id')).toBe(teamID);
      readCursors.push(query.get('after'));
      if (failure) return route.fulfill({ status: failure, json: { error: failure === 503 ? 'Service temporarily unavailable' : 'Administration access lost' } });
      return route.fulfill({ json: { items: [first], next_after: cursor } });
    });

    await page.goto(`/admin/repositories?team_id=${teamID}`);
    const rows = page.getByRole('list', { name: 'Instance repositories' });
    const retry = page.getByRole('button', { name: 'Try again' });
    await expect(rows.getByText(first.slug)).toBeVisible();
    failure = 503;
    await page.getByRole('button', { name: 'Load more repositories' }).click();
    await expect(page.getByRole('alert')).toHaveText('Service temporarily unavailable');
    await expect(rows.getByText(first.slug)).toBeVisible();

    failure = denied;
    if (denied === 401) await retry.click();
    else {
      await rows.getByRole('button', { name: `Archive ${first.slug}` }).click();
      await page.getByRole('button', { name: 'Archive repository', exact: true }).click();
    }
    await expect(page.getByRole('alert')).toHaveText('Administration access lost');
    await expect(rows).toHaveCount(0);
    await expect(page.getByRole('region', { name: /Confirm archive for/ })).toHaveCount(0);
    failure = 0;
    await retry.click();
    await expect(rows.getByText(first.slug)).toBeVisible();
    expect(readCursors).toEqual(denied === 401 ? [null, cursor, cursor, null] : [null, cursor, null]);
  });
}
