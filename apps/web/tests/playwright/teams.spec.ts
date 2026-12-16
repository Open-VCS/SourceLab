import { expect, test } from './fixture';
import type { Team, TeamMembership } from '../../src/lib/api/teams';

const owner = '00000000-0000-4000-8000-000000000081';
const person = '00000000-0000-4000-8000-000000000082';
const orgId = '00000000-0000-4000-8000-000000000083';
const ownerMembership = '00000000-0000-4000-8000-000000000084';
const memberId = '00000000-0000-4000-8000-000000000085';
const created = '2026-12-08T14:00:00Z';

for (const [width, colorScheme] of [[320, 'light'], [390, 'dark'], [1440, 'light']] as const) {
  test(`production surface creates a team and manages members at ${width}px in ${colorScheme}`, async ({ page, context, baseURL }) => {
    if (!baseURL) throw new Error('Preview URL required');
    await page.setViewportSize({ width, height: 850 });
    await page.emulateMedia({ colorScheme });
    await context.addCookies([{ name: 'sourcelab_csrf', value: 'org-csrf', url: baseURL }]);
    let actor = owner;
    let details: Team | undefined;
    let members: TeamMembership[] = [];
    let removalAttempts = 0;
    let releaseRemoval: () => void = () => {};
    const pendingRemoval = new Promise<void>((resolve) => { releaseRemoval = resolve; });
    const path = `**/api/v1/teams/${orgId}`;
    await page.route('**/api/v1/auth/me', (route) => route.fulfill({
      json: { user: { id: actor, username: actor === owner ? 'fern' : 'river', email: 'fixture@example.test' } },
    }));
    await page.route('**/api/v1/instance', (route) => route.fulfill({ json: {
      name: 'SourceLab', default_repository_visibility: 'private', allow_public_registration: true,
    } }));
    await page.route('**/api/v1/user/work/items?*', (route) => route.fulfill({ json: { items: [], counts: {}, next_offset: null } }));
    await page.route('**/api/v1/user/work/todos?*', (route) => route.fulfill({ json: { items: [], total: 0, next_offset: null } }));
    await page.route('**/api/v1/user/work/directory?*', (route) => {
      const qry = new URL(route.request().url()).searchParams;
      if (qry.get('view') !== 'teams' || !details) return route.fulfill({ json: { items: [], next_offset: null } });
      return route.fulfill({ json: { items: [{
        id: orgId, title: details.name, description: '', state: actor === owner ? 'owner' : 'developer',
        context: details.slug, href: `/dashboard/directory?view=team&id=${orgId}`,
      }], next_offset: null } });
    });
    await page.route('**/api/v1/teams', (route) => {
      expect(route.request().method()).toBe('POST');
      expect(route.request().headers()['x-csrf-token']).toBe('org-csrf');
      expect(route.request().postDataJSON()).toEqual({ name: 'Open Lab', slug: 'open-lab' });
      details = { id: orgId, name: 'Open Lab', slug: 'open-lab', created_at: created };
      members = [{ id: ownerMembership, user_id: owner, team_id: orgId, role: 'owner', username: 'fern', created_at: created }];
      return route.fulfill({ status: 201, json: details });
    });
    await page.route('**/api/v1/team-profiles/open-lab?*', (route) => {
      if (!details || !members.some(({ user_id }) => user_id === actor)) {
        return route.fulfill({ status: 404, json: { error: 'not found: team' } });
      }
      const view = new URL(route.request().url()).searchParams.get('view') === 'public' ? 'public' : 'member';
      return route.fulfill({ json: {
        name: details.name, slug: details.slug, view, member_team_id: orgId,
        can_publish: actor === owner, can_create_project: actor === owner, published: false,
        repositories: [], next_offset: null,
      } });
    });
    await page.route(`${path}/projects`, (route) => route.fulfill({ json: [] }));
    await page.route(path, (route) => route.fulfill({ json: details }));
    await page.route(`${path}/members**`, async (route) => {
      const req = route.request();
      if (req.method() === 'GET') return route.fulfill({ json: members });
      expect(req.headers()['x-csrf-token']).toBe('org-csrf');
      expect(actor).toBe(owner);
      if (req.method() === 'POST') {
        expect(req.postDataJSON()).toEqual({ username: 'river', role: 'developer' });
        const member: TeamMembership = {
          id: memberId, user_id: person, team_id: orgId, role: 'developer', username: 'river', created_at: created,
        };
        members = [...members, member];
        return route.fulfill({ status: 201, json: member });
      }
      expect(new URL(req.url()).pathname).toMatch(new RegExp(`/${memberId}$`));
      if (req.method() === 'PUT') {
        expect(req.postDataJSON()).toEqual({ role: 'reporter' });
        members = members.map((item) => item.id === memberId ? { ...item, role: 'reporter' } : item);
        return route.fulfill({ json: members.find(({ id }) => id === memberId) });
      }
      expect(req.method()).toBe('DELETE');
      if (++removalAttempts === 1) {
        return route.fulfill({ status: 409, json: { error: 'Membership could not be removed. Try again.' } });
      }
      await pendingRemoval;
      members = members.filter(({ id }) => id !== memberId);
      return route.fulfill({ status: 204 });
    });

    await page.goto('/dashboard/directory');
    await page.getByRole('button', { name: 'New team' }).click();
    await expect(page.getByLabel('Team name')).toBeFocused();
    await page.getByLabel('Team name').fill('Open Lab');
    await expect(page.getByLabel('Slug', { exact: true })).toHaveValue('open-lab');
    await page.getByRole('button', { name: 'Create team', exact: true }).click();
    await expect(page).toHaveURL(/\/open-lab$/);
    await expect(page.getByRole('heading', { name: 'Open Lab', exact: true })).toBeVisible();
    const views = page.getByRole('navigation', { name: 'Team view' });
    await views.getByRole('link', { name: 'Public', exact: true }).click();
    await expect(page.getByRole('heading', { name: 'Public repositories' })).toBeVisible();
    await expect(page.getByRole('button', { name: 'Members', exact: true })).toHaveCount(0);
    await views.getByRole('link', { name: 'Member', exact: true }).click();
    await page.getByRole('button', { name: 'Members', exact: true }).click();
    const roster = page.getByRole('region', { name: 'Team members' });
    await expect(roster.getByText('fern', { exact: true })).toBeVisible();
    await page.getByLabel('Username', { exact: true }).fill('river');
    await page.getByLabel('New member role').selectOption('developer');
    await page.getByRole('button', { name: 'Add member', exact: true }).click();
    await expect(page.getByText('Added river.', { exact: true })).toBeVisible();
    await page.getByLabel('Role for river').selectOption('reporter');
    await page.getByRole('button', { name: 'Save role', exact: true }).click();
    await expect(page.getByText('Updated river’s role to reporter.')).toBeVisible();
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);

    const currentURL = page.url();
    actor = person;
    await page.reload();
    await page.getByRole('button', { name: 'Members', exact: true }).click();
    await expect(roster.getByText('river', { exact: true })).toBeVisible();
    await expect(page.getByRole('button', { name: 'Add member', exact: true })).toHaveCount(0);
    await expect(page.getByLabel('Role for river')).toHaveCount(0);
    await expect(page.getByRole('button', { name: 'Remove river', exact: true })).toHaveCount(0);

    actor = owner;
    await page.goto(currentURL);
    await page.reload();
    await page.getByRole('button', { name: 'Members', exact: true }).click();
    const trigger = page.getByRole('button', { name: 'Remove river', exact: true });
    const dialog = page.getByRole('dialog', { name: 'Remove river?' });
    const cancel = dialog.getByRole('button', { name: 'Cancel', exact: true });
    const confirm = dialog.getByRole('button', { name: 'Confirm removal', exact: true });
    await trigger.press('Enter');
    await expect(dialog).toBeVisible();
    await expect(cancel).toBeFocused();
    await expect(dialog).toHaveAccessibleDescription('This removes access granted through this team.');
    expect(await dialog.evaluate((element) => element.matches(':modal') && element.scrollWidth === element.clientWidth)).toBe(true);
    await page.keyboard.press('Tab');
    await expect(confirm).toBeFocused();
    await page.keyboard.press('Escape');
    await expect(trigger).toBeFocused();
    await expect(dialog).toBeHidden();

    await trigger.click();
    await page.mouse.click(4, 4);
    await expect(trigger).toBeFocused();
    await expect(roster.getByText('river', { exact: true })).toBeVisible();
    await trigger.click();
    await cancel.click();
    await expect(trigger).toBeFocused();
    expect(removalAttempts).toBe(0);

    await trigger.press('Enter');
    await confirm.click();
    await expect(dialog.getByRole('alert')).toHaveText('Membership could not be removed. Try again.');
    await expect(cancel).toBeFocused();
    await confirm.click();
    try {
      await expect(dialog.getByRole('button', { name: 'Removing…' })).toBeDisabled();
      await page.keyboard.press('Escape');
      await page.mouse.click(4, 4);
      await expect(dialog).toBeVisible();
    } finally {
      releaseRemoval();
    }
    await expect(dialog).toBeHidden();
    await expect(page.getByRole('status')).toContainText('Removed river from the team.');
    await expect(page.getByRole('button', { name: 'Members', exact: true })).toBeFocused();
    await expect(roster.getByText('river', { exact: true })).toHaveCount(0);
    expect(removalAttempts).toBe(2);
    await page.getByRole('link', { name: 'All teams' }).click();
    await expect(page.getByRole('link', { name: 'Open Lab', exact: true })).toBeVisible();
  });
}

test('production surface hides Team creation when disabled without hiding membership', async ({ page }) => {
  await page.route('**/api/v1/auth/me', (route) => route.fulfill({
    json: { user: { id: person, username: 'river', email: 'fixture@example.test', is_admin: false } },
  }));
  await page.route('**/api/v1/instance', (route) => route.fulfill({ json: {
    name: 'SourceLab', default_repository_visibility: 'private', allow_public_registration: true,
    allow_user_team_creation: false, allow_user_access_group_creation: true,
  } }));
  await page.route('**/api/v1/user/work/directory?*', (route) => route.fulfill({ json: { items: [{
    id: orgId, title: 'Open Lab', description: '', state: 'developer', context: 'open-lab',
    href: `/dashboard/directory?view=team&id=${orgId}`,
  }], next_offset: null } }));
  await page.goto('/dashboard/directory');
  await expect(page.getByRole('link', { name: 'Open Lab' })).toBeVisible();
  await expect(page.getByRole('button', { name: 'New team' })).toHaveCount(0);
});
