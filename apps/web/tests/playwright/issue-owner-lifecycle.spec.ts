import { expect, test } from './fixture';

for (const [width, colorScheme] of [[320, 'light'], [390, 'dark'], [1440, 'light']] as const) {
  test(`real server: only a repository moderator can delete an issue its author closed at ${width}px`, async ({
    page, context, browser, baseURL,
  }, info) => {
    test.skip(info.project.name !== 'api', 'Requires a real SourceLab server and stock Lore.');
    if (!baseURL) throw new Error('SourceLab URL required');
    const origin = baseURL;
    const owner = await browser.newContext({ baseURL });
    try {
      const tag = `${Date.now().toString(36)}-${width}`;
      async function register(account: typeof context, username: string) {
        const result = await account.request.post('/api/v1/auth/register', {
          headers: { Origin: origin },
          data: { username, email: `${username}@example.test`, password: 'disposable-issue-lifecycle-password' },
        });
        expect(result.status(), await result.text()).toBe(201);
        const csrf = (await account.cookies()).find(({ name }) => name === 'sourcelab_csrf')?.value;
        if (!csrf) throw new Error('Missing session CSRF cookie');
        const identity = await account.request.get('/api/v1/auth/me');
        expect(identity.status(), await identity.text()).toBe(200);
        const { user } = await identity.json() as { user: { id: string; is_admin: boolean } };
        return { ...user, headers: { Origin: origin, 'X-CSRF-Token': csrf } };
      }
      // Reserve the first-account administrator grant so ownership, not instance
      // administration, is what permits the owner to delete the issue.
      const bootstrap = await browser.newContext({ baseURL });
      try {
        await register(bootstrap, `bootstrap-${tag}`);
      } finally {
        await bootstrap.close();
      }
      const ownerName = `owner-${tag}`;
      const ownerSession = await register(owner, ownerName);
      expect(ownerSession.is_admin).toBe(false);
      const creator = await register(context, `creator-${tag}`);
      expect(creator.is_admin).toBe(false);

      async function create(account: typeof context, headers: Record<string, string>, path: string, data: Record<string, string>) {
        const result = await account.request.post(path, { headers, data });
        expect(result.status(), await result.text()).toBe(201);
        return (await result.json()) as { id: string };
      }
      const team = await create(owner, ownerSession.headers, '/api/v1/teams', { slug: `issue-${tag}`, name: 'Issue test team' });
      const project = await create(owner, ownerSession.headers, `/api/v1/teams/${team.id}/projects`, { slug: 'renderer', name: 'Renderer' });
      const repo = await create(owner, ownerSession.headers, `/api/v1/projects/${project.id}/repos`, { slug: 'assets', visibility: 'private' });
      const resource = `/api/v1/repos/${repo.id}`;
      await create(owner, ownerSession.headers, `${resource}/collaborators`, { user_id: creator.id, role: 'write' });
      const title = 'Issue author can close but cannot delete';
      const issue = await create(context, creator.headers, `${resource}/issues`, { title, body: 'Disposable issue fixture.' });
      const api = `${resource}/issues/${issue.id}`;
      const list = `/${ownerName}/assets/issues`;
      await page.setViewportSize({ width, height: 840 });
      await page.emulateMedia({ colorScheme });
      await page.goto(`${list}/${issue.id}`);
      await expect(page.getByRole('heading', { name: title })).toBeVisible();
      await page.getByRole('button', { name: 'Close issue', exact: true }).press('Enter');
      await expect(page.getByRole('button', { name: 'Reopen issue', exact: true })).toBeVisible();
      await expect(page.getByRole('button', { name: 'Delete issue', exact: true })).toHaveCount(0);
      await page.getByRole('button', { name: 'Reopen issue', exact: true }).press('Enter');
      await page.getByRole('button', { name: 'Close issue', exact: true }).press('Enter');
      await expect(page.getByRole('button', { name: 'Reopen issue', exact: true })).toBeVisible();
      await page.reload();
      await expect(page.getByRole('heading', { name: title })).toBeVisible();
      await expect(page.getByRole('button', { name: 'Delete issue', exact: true })).toHaveCount(0);
      const saved = await context.request.get(api);
      expect(saved.status(), await saved.text()).toBe(200);
      expect(await saved.json()).toMatchObject({ state: 'closed', can_close: true, can_delete: false });
      expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);

      const ownerPage = await owner.newPage();
      await ownerPage.setViewportSize({ width, height: 840 });
      await ownerPage.emulateMedia({ colorScheme });
      await ownerPage.goto(`${list}/${issue.id}`);
      const trigger = ownerPage.getByRole('button', { name: 'Delete issue', exact: true });
      await trigger.press('Enter');
      const dialog = ownerPage.getByRole('dialog', { name: 'Delete issue?' });
      const cancel = dialog.getByRole('button', { name: 'Cancel' });
      await expect(cancel).toBeFocused();
      await cancel.press('Enter');
      await expect(dialog).toBeHidden();
      await expect(trigger).toBeFocused();
      const ownerView = await owner.request.get(api);
      expect(ownerView.status(), await ownerView.text()).toBe(200);
      expect(await ownerView.json()).toMatchObject({ state: 'closed', can_delete: true });
      await trigger.press('Enter');
      await dialog.getByRole('button', { name: 'Delete issue', exact: true }).press('Enter');
      await expect(ownerPage).toHaveURL(list);
      expect((await context.request.get(api)).status()).toBe(404);
    } finally {
      await owner.close();
    }
  });
}
