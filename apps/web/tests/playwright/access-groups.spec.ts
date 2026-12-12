import { expect, test, type BrowserContext } from '@playwright/test';

const password = 'disposable-access-groups-passphrase';

for (const [device, width, colorScheme] of [
  ['desktop', 1280, 'light'], ['mobile', 390, 'dark'],
] as const) {
  test(`real server: manage a team team on ${device}`, async ({ browser, baseURL }, info) => {
    test.skip(info.project.name !== 'api', 'Requires a disposable VersionLab server with compiled frontend and stock Lore.');
    if (!baseURL) throw new Error('VersionLab URL is required');
    const origin = baseURL;
    const tag = `${Date.now().toString(36)}-${device}`;
    const owner = await browser.newContext({ baseURL, viewport: { width, height: 900 }, colorScheme });
    const member = await browser.newContext({ baseURL, colorScheme });
    async function register(context: BrowserContext, username: string) {
      const result = await context.request.post('/api/v1/auth/register', {
        headers: { Origin: origin },
        data: { username, email: `${username}@example.test`, password },
      });
      expect(result.status()).toBe(201);
      const csrf = (await context.cookies()).find(({ name }) => name === 'versionlab_csrf')?.value;
      if (!csrf) throw new Error('Missing CSRF cookie after sign-up');
      return { Origin: origin, 'X-CSRF-Token': csrf };
    }
    try {
      const memberName = `team-user-${tag}`;
      const headers = await register(owner, `team-owner-${tag}`);
      await register(member, memberName);
      async function create(path: string, data: object) {
        const result = await owner.request.post(path, { headers, data });
        expect(result.status(), `${path}: ${await result.text()}`).toBe(201);
        return await result.json() as { id: string };
      }
      const org = await create('/api/v1/teams', { name: 'Studio Team Lab', slug: `studio-${tag}` });
      const orgPath = `/api/v1/teams/${org.id}`;
      const withoutCSRF = await owner.request.post(`${orgPath}/access-groups`, {
        headers: { Origin: origin }, data: { name: 'Unauthorized request' },
      });
      expect(withoutCSRF.status()).toBe(401);
      await create(`${orgPath}/members`, { username: memberName, role: 'guest' });
      const project = await create(`${orgPath}/projects`, { name: 'Prototype Game', slug: 'prototype' });
      const repo = await create(`/api/v1/projects/${project.id}/repos`, { slug: 'tools', visibility: 'private' });
      const other = await create(`/api/v1/projects/${project.id}/repos`, { slug: 'assets', visibility: 'private' });
      const permissions = async (id: string, write: boolean) => {
        const result = await member.request.get(`/api/v1/repos/${id}/permissions`);
        expect(result.status()).toBe(200);
        expect(await result.json()).toMatchObject({ can_view: true, can_write: write, can_admin: false });
      };
      await permissions(repo.id, false);
      const page = await owner.newPage();
      const directory = `/dashboard/directory?view=team&id=${org.id}`;
      await page.goto(directory);
      await page.getByRole('button', { name: 'Access groups', exact: true }).click();
      await page.getByRole('button', { name: 'New access group' }).click();
      const name = page.getByRole('textbox', { name: 'Access group name' });
      await expect(name).toBeFocused();
      await name.fill('Build Tools');
      await expect(page.getByText('Remove whitespace from the access group name.')).toBeVisible();
      await expect(page.getByRole('button', { name: 'Create access group' })).toBeDisabled();
      await name.fill('Build-Tools');
      await page.getByRole('button', { name: 'Create access group' }).click();
      await expect(page.getByText('Created Build-Tools.')).toBeVisible();
      const teams = page.getByRole('region', { name: 'Build-Tools', exact: true });
      const section = (label: string) => teams.getByRole('button', { name: label, exact: true });
      const account = teams.getByRole('checkbox', { name: memberName, exact: false });
      await expect(section('Members')).toHaveAttribute('aria-pressed', 'true');
      const creator = teams.getByRole('checkbox', { name: `team-owner-${tag}`, exact: false });
      await expect(creator).toBeChecked();
      await expect(creator).toBeDisabled();
      await expect(teams.getByText('Access group owner', { exact: true })).toBeVisible();
      await expect(teams.getByText(/Created by:/)).toContainText(`team-owner-${tag}`);
      await expect(teams.getByRole('checkbox', { name: 'prototype/tools' })).toHaveCount(0);
      await teams.getByRole('searchbox', { name: 'Find members' }).fill(memberName);
      await account.check();
      await expect(section('Repositories')).toBeDisabled();
      await section('Discard changes').click();
      await expect(account).not.toBeChecked();
      await account.check();
      await section('Save members').click();
      await expect(section('Repositories')).toBeEnabled();
      await permissions(repo.id, false);

      await section('Repositories').click();
      await expect(account).toHaveCount(0);
      const tools = teams.getByRole('checkbox', { name: 'prototype/tools' });
      await teams.getByRole('searchbox', { name: 'Find repositories' }).fill('tools');
      await expect(teams.getByRole('checkbox', { name: 'prototype/assets' })).toHaveCount(0);
      await tools.check();
      await section('Save repository access').click();
      await expect(page.getByText('Saved Build-Tools.')).toBeVisible();
      await permissions(repo.id, true);
      await permissions(other.id, false);
      expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
      if (process.env.VERSIONLAB_TEAM_EVIDENCE) {
        await page.screenshot({ path: `${process.env.VERSIONLAB_TEAM_EVIDENCE}/teams-${device}.png`, fullPage: true });
      }

      await page.reload();
      await page.getByRole('button', { name: 'Access groups', exact: true }).click();
      await expect(page.getByText('2 members', { exact: true })).toBeVisible();
      await expect(page.getByText('1 repository', { exact: true })).toBeVisible();
      await page.getByRole('button', { name: 'Build-Tools', exact: true }).click();
      await expect(account).toBeChecked();
      await section('Repositories').click();
      await expect(tools).toBeChecked();
      await tools.uncheck();
      await section('Save repository access').click();
      await expect(page.getByText('Saved Build-Tools.')).toBeVisible();
      await permissions(repo.id, false);

      await section('Settings').click();
      await name.fill('Build\u2003Engineers');
      await expect(section('Save access group')).toBeDisabled();
      await name.fill('Build-Engineers');
      await section('Save access group').click();
      const renamed = page.getByRole('region', { name: 'Build-Engineers', exact: true });
      await expect(renamed.getByText('Saved Build-Engineers.')).toBeVisible();
      await renamed.getByRole('button', { name: 'Runners', exact: true }).click();
      await expect(renamed.getByText('No active runner registrations.')).toBeVisible();
      const guest = await member.newPage();
      await guest.goto(directory);
      await expect(guest.getByRole('heading', { name: 'Studio Team Lab' })).toBeVisible();
      await expect(guest.getByRole('button', { name: 'Access groups', exact: true })).toHaveCount(0);

      await renamed.getByRole('button', { name: 'Settings', exact: true }).click();
      await renamed.getByRole('combobox', { name: 'Access group owner', exact: true }).selectOption({ label: memberName });
      await renamed.getByRole('button', { name: 'Save access group', exact: true }).click();
      await expect(renamed.getByText(/Created by:/)).toContainText(memberName);
      await expect(renamed.getByText(/Created by:/)).toContainText(`team-owner-${tag}`);

      await guest.reload();
      await guest.getByRole('button', { name: 'Access groups', exact: true }).click();
      await guest.getByRole('button', { name: 'Build-Engineers', exact: true }).click();
      const ownedTeam = guest.getByRole('region', { name: 'Build-Engineers', exact: true });
      await expect(ownedTeam.getByRole('button', { name: 'Repositories', exact: true })).toHaveCount(0);
      await expect(ownedTeam.getByRole('button', { name: 'Runners', exact: true })).toHaveCount(0);
      await ownedTeam.getByRole('textbox', { name: 'Access group name' }).fill('Build-Specialists');
      await ownedTeam.getByRole('button', { name: 'Save access group', exact: true }).click();
      await expect(guest.getByText('Saved Build-Specialists.')).toBeVisible();

      await page.reload();
      await page.getByRole('button', { name: 'Access groups', exact: true }).click();
      await page.getByRole('button', { name: 'Build-Specialists', exact: true }).click();
      const assigned = page.getByRole('region', { name: 'Build-Specialists', exact: true });
      await assigned.getByRole('button', { name: 'Settings', exact: true }).click();
      const danger = assigned.getByRole('region', { name: 'Delete access group' });
      const remove = danger.getByRole('button', { name: 'Delete Build-Specialists' });
      const errorTone = colorScheme === 'dark' ? 'rgb(240, 120, 120)' : 'rgb(160, 44, 55)';
      await expect(danger).toHaveCSS('border-inline-start-color', errorTone);
      await expect(remove).toHaveCSS('color', errorTone);
      await remove.click();
      await assigned.getByRole('button', { name: 'Confirm deletion' }).click();
      await expect(page.getByText('Deleted Build-Specialists.')).toBeVisible();
    } finally {
      await Promise.all([owner.close(), member.close()]);
    }
  });
}
