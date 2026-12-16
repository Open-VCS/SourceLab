import { expect, test } from './fixture';

const settings = '/api/v1/user/work/notification-preferences';
const inbox = '/dashboard/notifications';

const viewports = [320, 390, 1440] as const;
const schemes = ['light', 'dark'] as const;
const variants = viewports.flatMap((width) => schemes.map((scheme) => [width, scheme] as const));

for (const [width, colorScheme] of variants) {
  test(`real server: in-app notification preference changes watched activity at ${width}px in ${colorScheme}`, async ({ page, context, browser, baseURL }, info) => {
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
      const pending = Promise.withResolvers<void>();
      const changes: unknown[] = [];
      const settingRoute = `**${settings}/issues`;
      await page.route(settingRoute, async (route) => {
        const request = route.request();
        expect(request.method()).toBe('PUT');
        changes.push(request.postDataJSON());
        await pending.promise;
        await route.continue();
      });
      try {
        await issues.press('Space');
        await expect.poll(() => changes).toEqual([{ enabled: false }]);
        await expect(issues).toBeFocused();
        await expect(issues).toHaveAttribute('aria-disabled', 'true');
        await page.keyboard.press('Space');
        const box = await issues.boundingBox();
        if (!box) throw new Error('Issues checkbox must remain visible while saving');
        await page.mouse.click(box.x + box.width / 2, box.y + box.height / 2);
        await expect(issues).not.toBeChecked();
        await page.keyboard.press('Tab');
        await expect(controls.getByRole('checkbox', { name: 'Pull requests' })).toBeFocused();
      } finally {
        pending.resolve();
      }
      await expect(controls.getByRole('status')).toHaveText('Issues preference saved.');
      await expect(controls.getByRole('checkbox', { name: 'Pull requests' })).toBeFocused();
      expect(changes).toEqual([{ enabled: false }]);
      await page.unroute(settingRoute);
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

test('notification preference failures keep the checkbox focused, roll back and allow a keyboard retry', async ({ page }, info) => {
  test.skip(info.project.name !== 'preview', 'Exercises the compiled failure path with a controlled response.');
  await page.setViewportSize({ width: 320, height: 840 });
  await page.emulateMedia({ colorScheme: 'dark' });
  await page.route('**/api/v1/auth/me', (route) => route.fulfill({ json: {
    user: { id: '00000000-0000-4000-8000-000000000105', username: 'river', email: 'river@example.test' },
  } }));
  const pending = Promise.withResolvers<void>();
  const changes: unknown[] = [];
  await page.route(`**${settings}/issues`, async (route) => {
    changes.push(route.request().postDataJSON());
    if (changes.length === 1) {
      await pending.promise;
      await route.fulfill({ status: 500, json: { error: 'Unable to save the preference' } });
      return;
    }
    await route.fulfill({ json: { enabled: false } });
  });
  await page.goto('/@me/preferences#notification-preferences');
  const controls = page.getByRole('region', { name: 'Notifications', exact: true });
  const issues = controls.getByRole('checkbox', { name: 'Issues' });
  try {
    await issues.press('Space');
    await expect.poll(() => changes).toEqual([{ enabled: false }]);
    await expect(issues).toBeFocused();
    await expect(issues).not.toBeChecked();
  } finally {
    pending.resolve();
  }
  await expect(controls.getByRole('alert')).toHaveText('Could not save the issues preference. Try again.');
  await expect(issues).toBeChecked();
  await expect(issues).toBeFocused();
  await expect(issues).toBeEnabled();
  await page.keyboard.press('Space');
  await expect(controls.getByRole('status')).toHaveText('Issues preference saved.');
  await expect(issues).not.toBeChecked();
  await expect(issues).toBeFocused();
  expect(changes).toEqual([{ enabled: false }, { enabled: false }]);
});
