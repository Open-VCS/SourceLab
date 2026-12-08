import { expect, test, type BrowserContext } from '@playwright/test';

const password = 'disposable-organisation-teams-passphrase';

for (const [device, width, colorScheme] of [
  ['desktop', 1280, 'light'], ['mobile', 390, 'dark'],
] as const) {
  test(`real server: manage an organisation team on ${device}`, async ({ browser, baseURL }, info) => {
    test.skip(info.project.name !== 'api', 'Requires a disposable SourceLab server with compiled frontend and stock Lore.');
    if (!baseURL) throw new Error('SourceLab URL is required');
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
      const csrf = (await context.cookies()).find(({ name }) => name === 'sourcelab_csrf')?.value;
      if (!csrf) throw new Error('Missing CSRF cookie after sign-up');
      return { Origin: origin, 'X-CSRF-Token': csrf };
    }
    try {
      const memberName = `team-user-${tag}`;
      const headers = await register(owner, `team-owner-${tag}`);
      await register(member, memberName);
      async function create(path: string, data: object) {
        const result = await owner.request.post(path, { headers, data });
        expect(result.status()).toBe(201);
        return await result.json() as { id: string };
      }
      const org = await create('/api/v1/organisations', { name: 'Studio Team Lab', slug: `studio-${tag}` });
      const orgPath = `/api/v1/organisations/${org.id}`;
      const withoutCSRF = await owner.request.post(`${orgPath}/teams`, {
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
      const directory = `/dashboard/directory?view=organisation&id=${org.id}`;
      await page.goto(directory);
      await page.getByRole('button', { name: 'Teams', exact: true }).click();
      await page.getByRole('button', { name: 'New team' }).click();
      const name = page.getByRole('textbox', { name: 'Team name' });
      await expect(name).toBeFocused();
      await name.fill('Build Tools');
      await page.getByRole('checkbox', { name: memberName, exact: false }).check();
      await page.getByRole('checkbox', { name: 'prototype/tools' }).check();
      await page.getByRole('button', { name: 'Create team' }).click();
      await expect(page.getByText('Created Build Tools.')).toBeVisible();
      await permissions(repo.id, true);
      await permissions(other.id, false);
      await page.reload();
      await page.getByRole('button', { name: 'Teams', exact: true }).click();
      await page.getByRole('button', { name: 'Edit Build Tools' }).click();
      await expect(page.getByRole('checkbox', { name: 'prototype/tools' })).toBeChecked();
      await expect(page.getByRole('checkbox', { name: memberName, exact: false })).toBeChecked();
      expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
      await name.fill('Build Engineers');
      await page.getByRole('checkbox', { name: 'prototype/tools' }).uncheck();
      await page.getByRole('button', { name: 'Save team' }).click();
      await expect(page.getByText('Saved Build Engineers.')).toBeVisible();
      await permissions(repo.id, false);
      await page.getByRole('button', { name: 'Delete Build Engineers' }).click();
      await page.getByRole('button', { name: 'Confirm deletion' }).click();
      await expect(page.getByText('Deleted Build Engineers.')).toBeVisible();
      const guest = await member.newPage();
      await guest.goto(directory);
      await expect(guest.getByRole('heading', { name: 'Studio Team Lab' })).toBeVisible();
      await expect(guest.getByRole('button', { name: 'Teams', exact: true })).toHaveCount(0);
    } finally {
      await Promise.all([owner.close(), member.close()]);
    }
  });
}
