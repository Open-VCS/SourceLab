import { expect, test } from './fixture';

const settings = '/api/v1/user/work/notification-preferences';
const inbox = '/dashboard/notifications';

for (const [width, colorScheme] of [[1440, 'light'], [390, 'dark'], [320, 'light']] as const) {
  test(`real server: in-app notification preference changes watched activity at ${width}px`, async ({ page, context, browser, baseURL }, info) => {
    test.skip(info.project.name !== 'api', 'Requires a real SourceLab server and stock Lore.');
    if (!baseURL) throw new Error('SourceLab URL required');
    const origin = baseURL;
    const actor = await browser.newContext({ baseURL });
    try {
      const tag = `${Date.now().toString(36)}-${width}`;
      const register = async (account: typeof context, username: string) => {
        const result = await account.request.post('/api/v1/auth/register', {
          headers: { Origin: origin },
          data: { username, email: `${username}@example.test`, password: 'disposable-notification-test-passphrase' },
        });
        expect(result.status(), await result.text()).toBe(201);
        const csrf = (await account.cookies()).find(({ name }) => name === 'sourcelab_csrf')?.value;
        if (!csrf) throw new Error('Missing session CSRF cookie');
        return { Origin: origin, 'X-CSRF-Token': csrf };
      };
      const viewerHeaders = await register(context, `viewer-${tag}`);
      const actorHeaders = await register(actor, `author-${tag}`);
      const create = async (url: string, data: Record<string, string>) => {
        const result = await actor.request.post(url, { headers: actorHeaders, data });
        expect(result.status(), await result.text()).toBe(201);
        return (await result.json()) as { id: string };
      };
      const team = await create('/api/v1/teams', { name: 'Notification test team', slug: `notify-${tag}` });
      const project = await create(`/api/v1/teams/${team.id}/projects`, { name: 'Test', slug: 'project' });
      const repo = await create(`/api/v1/projects/${project.id}/repos`, { slug: 'watch-me', visibility: 'public' });
      const repoPath = `/api/v1/repos/${repo.id}`;
      expect((await context.request.put(`${repoPath}/watch`, { headers: viewerHeaders })).status()).toBe(200);
      // The watch is committed separately before the other account creates an issue.
      const issue = 'Current watched issue';
      await create(`${repoPath}/issues`, { title: issue, body: 'Current collaboration work' });
      await page.setViewportSize({ width, height: 840 });
      await page.emulateMedia({ colorScheme });
      await page.goto(inbox);
      const issueLink = page.getByRole('link', { name: issue });
      await expect(issueLink).toBeVisible();
      await page.getByRole('button', { name: `Mark “${issue}” as read` }).press('Enter');
      await expect(issueLink).toBeFocused();
      expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
      await expect(page.getByText('Read', { exact: true })).toBeVisible();
      await page.getByRole('link', { name: 'notification preferences' }).click();
      const controls = page.getByRole('region', { name: 'Notifications', exact: true });
      const issues = controls.getByRole('checkbox', { name: 'Issues' });
      await expect(issues).toBeChecked();
      await expect(controls.getByRole('checkbox', { name: 'Pull requests' })).toBeChecked();
      await expect(controls.getByRole('checkbox', { name: 'Reviews' })).toBeChecked();
      const denied = await context.request.put(`${settings}/issues`, { headers: { Origin: origin }, data: { enabled: false } });
      expect(denied.ok()).toBe(false);
      expect((await (await context.request.get(settings)).json()).enabled.issues).toBe(true);
      await issues.press('Space');
      await expect(issues).not.toBeChecked();
      await expect(controls.getByRole('status')).toHaveText('Issues preference saved.');
      await page.reload();
      await expect(issues).not.toBeChecked();
      expect((await (await actor.request.get(settings)).json()).enabled.issues).toBe(true);
      await controls.getByRole('link', { name: 'in-app inbox' }).click();
      await expect(page.getByText('No matching notifications.', { exact: false })).toBeVisible();
      await expect(page.getByRole('link', { name: issue })).toHaveCount(0);
      expect((await (await context.request.get(`${repoPath}/watch`)).json()).watching).toBe(true);
      await page.getByRole('link', { name: 'notification preferences' }).click();
      await issues.press('Space');
      await expect(issues).toBeChecked();
      await expect(controls.getByRole('status')).toHaveText('Issues preference saved.');
      expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
      await controls.getByRole('link', { name: 'in-app inbox' }).click();
      await expect(page.getByRole('link', { name: issue })).toBeVisible();
      await expect(page.getByText('Read', { exact: true })).toBeVisible();
    } finally {
      await actor.close();
    }
  });
}
