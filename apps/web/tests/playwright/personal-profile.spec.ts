import { expect, test } from './fixture';

for (const [width, theme] of [[320, 'light'], [390, 'dark'], [1440, 'light'], [1440, 'dark']] as const) {
  test(`real server: account menu opens a private profile and opt-in can be revoked at ${width}px in ${theme}`, async (
    { page, context, browser, baseURL },
    info,
  ) => {
    test.skip(info.project.name !== 'api', 'Requires a real SourceLab server and stock Lore.');
    if (!baseURL) throw new Error('SourceLab URL is required');
    await page.setViewportSize({ width, height: 850 });
    await page.emulateMedia({ colorScheme: theme });
    const tag = `${Date.now().toString(36)}-${width}-${theme}`;
    const username = `profile-${tag}`;
    const email = `${username}@example.test`;
    const publicSlug = 'public-rendering-tools';
    const privateSlug = 'unreleased-project';
    const registration = await context.request.post('/api/v1/auth/register', {
      headers: { Origin: baseURL },
      data: { username, email, password: 'disposable-profile-browser-passphrase' },
    });
    expect(registration.status(), await registration.text()).toBe(201);
    const csrf = (await context.cookies()).find(({ name }) => name === 'sourcelab_csrf')?.value;
    if (!csrf) throw new Error('Missing CSRF cookie');
    async function create(path: string, data: Record<string, string>) {
      const response = await context.request.post(path, { headers: { Origin: baseURL as string, 'X-CSRF-Token': csrf as string }, data });
      expect(response.status(), await response.text()).toBe(201);
      return await response.json() as { id: string };
    }
    const org = await create('/api/v1/teams', { slug: `org-${tag}`, name: 'Profile test studio' });
    const project = await create(`/api/v1/teams/${org.id}/projects`, { slug: 'test', name: 'Test' });
    await create(`/api/v1/projects/${project.id}/repos`, { slug: publicSlug, visibility: 'public' });
    await create(`/api/v1/projects/${project.id}/repos`, { slug: privateSlug, visibility: 'private' });

    const guest = await browser.newContext({ baseURL, colorScheme: theme, viewport: { width, height: 850 } });
    try {
      const visitor = await guest.newPage();
      const namedURL = `/users/${username}/profile`;
      const namedAPI = `/api/v1${namedURL}`;
      await visitor.goto('/@me');
      await expect(visitor).toHaveURL(/\/sign-in\?return_to=/);
      expect(new URL(visitor.url()).searchParams.get('return_to')).toBe('/@me');
      expect((await guest.request.get(namedAPI)).status()).toBe(404);

      await page.goto('/dashboard');
      await page.getByRole('button', { name: `Account menu for ${username}` }).press('Enter');
      await page.getByRole('menuitem', { name: 'Profile', exact: true }).press('Enter');
      await expect(page).toHaveURL(/\/@me\/?$/);
      await expect(page.getByRole('heading', { name: username, exact: true })).toBeVisible();
      await expect(page.getByText('Private profile', { exact: true })).toBeVisible();
      await expect(page.getByRole('link', { name: 'Account settings' })).toHaveAttribute('href', /@me\/preferences/);
      await expect(page.getByRole('link', { name: privateSlug })).toBeVisible();
      await expect(page.getByRole('link', { name: publicSlug })).toBeVisible();
      await expect(page.getByRole('main')).not.toContainText(email);

      const displayName = 'Aurora Rendering and World Tools Studio';
      const bio = 'Independent game development.';
      const readme = '**Tools for artists** and developers.';
      const noCSRF = await context.request.put('/api/v1/user/profile', { headers: { Origin: baseURL }, data: { published: true } });
      expect([401, 403]).toContain(noCSRF.status());
      const editProfile = page.getByRole('button', { name: 'Edit profile' });
      await editProfile.press('Enter');
      const editorHeading = page.getByRole('heading', { name: 'Edit profile' });
      await expect(editorHeading).toBeFocused();
      await expect(editorHeading).toBeInViewport({ ratio: 1 });
      await page.keyboard.press('Tab');
      await expect(page.getByLabel('Display name')).toBeFocused();
      await page.getByLabel('Display name').fill(displayName);
      await page.getByLabel('Bio').fill(bio);
      await page.getByLabel('Profile README (Markdown)').fill(readme);
      await page.getByRole('checkbox', { name: 'Make this profile public' }).check();
      await page.getByRole('button', { name: 'Save profile', exact: true }).click();
      await expect(editProfile).toBeFocused();
      await expect(page.getByRole('heading', { name: displayName })).toBeVisible();
      await expect(page.getByRole('link', { name: 'View public profile' })).toHaveAttribute('href', new RegExp(`users/${username}/profile$`));

      await visitor.goto(namedURL);
      await expect(visitor.getByRole('heading', { name: displayName })).toBeVisible();
      await expect(visitor.getByText(bio)).toBeVisible();
      await expect(visitor.locator('strong').getByText('Tools for artists')).toBeVisible();
      await expect(visitor.getByRole('link', { name: publicSlug })).toBeVisible();
      await expect(visitor.getByRole('link', { name: privateSlug })).toHaveCount(0);
      await expect(visitor.getByRole('main')).not.toContainText(email);
      await expect(visitor.getByRole('main')).not.toContainText('Member since');
      await expect(visitor.getByRole('button', { name: 'Edit profile' })).toHaveCount(0);
      expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
      expect(await visitor.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
      if (width >= 1000) {
        const title = await visitor.getByRole('heading', { name: displayName }).boundingBox();
        const panel = await visitor.getByRole('heading', { name: 'Profile README' }).boundingBox();
        expect((panel?.x ?? 0) - (title?.x ?? 0)).toBeGreaterThan(180);
      }
      await page.reload();
      await expect(page.getByRole('heading', { name: displayName })).toBeVisible();
      await page.getByRole('button', { name: 'Edit profile' }).click();
      await page.getByRole('checkbox', { name: 'Make this profile public' }).uncheck();
      await page.getByRole('button', { name: 'Save profile', exact: true }).click();
      await expect(page.getByText('Private profile', { exact: true })).toBeVisible();
      expect((await guest.request.get(namedAPI)).status()).toBe(404);
      const revoked = visitor.waitForResponse((response) => new URL(response.url()).pathname === namedAPI);
      await visitor.reload();
      expect((await revoked).status()).toBe(404);
      await expect(visitor.getByRole('heading', { name: 'Profile not found' })).toBeVisible();
    } finally {
      await guest.close();
    }
  });
}
