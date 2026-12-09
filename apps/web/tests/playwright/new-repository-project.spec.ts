import { expect, test, type BrowserContext } from '@playwright/test';

for (const [width, colorScheme] of [[1280, 'light'], [390, 'dark']] as const) {
  test(`create a Lore repository in a selected project at ${width}px`, async ({ browser, baseURL }, info) => {
    test.skip(info.project.name !== 'api', 'Requires a disposable SourceLab server with stock Lore.');
    if (!baseURL) throw new Error('SourceLab URL is required');
    const origin = baseURL;
    const context = await browser.newContext({ baseURL, viewport: { width, height: 900 }, colorScheme });
    const other = await browser.newContext({ baseURL });
    const tag = `${Date.now().toString(36)}-${width}`;
    const username = `creator-${tag}`;

    async function register(ctx: BrowserContext, name: string) {
      const response = await ctx.request.post('/api/v1/auth/register', {
        headers: { Origin: origin },
        data: { username: name, email: `${name}@example.test`, password: 'disposable-project-picker-test-passphrase' },
      });
      expect(response.status()).toBe(201);
      const csrf = (await ctx.cookies()).find(({ name }) => name === 'sourcelab_csrf')?.value;
      if (!csrf) throw new Error('Expected CSRF cookie');
      return { Origin: origin, 'X-CSRF-Token': csrf };
    }
    async function project(ctx: BrowserContext, headers: Record<string, string>, slug: string) {
      const org = await ctx.request.post('/api/v1/organisations', {
        headers, data: { name: 'Game Studio', slug },
      });
      expect(org.status()).toBe(201);
      const organisation = await org.json() as { id: string };
      const response = await ctx.request.post(`/api/v1/organisations/${organisation.id}/projects`, {
        headers, data: { name: 'Shared Name', slug: 'shared-name' },
      });
      expect(response.status()).toBe(201);
      const { id } = await response.json() as { id: string };
      return { orgID: organisation.id, projectID: id };
    }

    try {
      const headers = await register(context, username);
      const otherHeaders = await register(other, `other-${tag}`);
      const page = await context.newPage();
      await page.goto('/repositories/new');
      const picker = page.getByRole('combobox', { name: /^Project/ });
      await expect(picker).toHaveValue(/^[a-f0-9-]{36}$/);
      await expect(picker.locator('option:checked')).toHaveText('Default Project (personal)');
      const firstSlug = `studio-a-${tag}`;
      const secondSlug = `studio-b-${tag}`;
      const first = await project(context, headers, firstSlug);
      const second = await project(other, otherHeaders, secondSlug);
      const denied = await project(other, otherHeaders, `studio-c-${tag}`);
      for (const [id, role] of [[second.orgID, 'maintainer'], [denied.orgID, 'developer']]) {
        const membership = await other.request.post(`/api/v1/organisations/${id}/members`, {
          headers: otherHeaders, data: { username, role },
        });
        expect(membership.status()).toBe(201);
      }
      await page.reload();
      await expect(picker.locator('option')).toHaveCount(3);
      await expect(picker.locator('option:checked')).toHaveText('Default Project (personal)');
      await expect(picker.locator(`option[value="${first.projectID}"]`)).toContainText(firstSlug);
      await expect(picker.locator(`option[value="${second.projectID}"]`)).toContainText(secondSlug);
      await expect(picker.locator(`option[value="${denied.projectID}"]`)).toHaveCount(0);
      expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
      const forbidden = await context.request.post(`/api/v1/projects/${denied.projectID}/repos`, {
        headers, data: { slug: 'denied-repository', visibility: 'private' },
      });
      expect(forbidden.status()).toBe(403);

      await picker.selectOption(second.projectID);
      await page.getByRole('textbox', { name: /^Repository name/ }).fill('Game Assets');
      await page.getByRole('textbox', { name: /^Description/ }).fill('Repository description from the create form.');
      const created = page.waitForResponse((response) =>
        response.url().endsWith(`/projects/${second.projectID}/repos`) &&
        response.request().method() === 'POST');
      await page.getByRole('button', { name: 'Create repository', exact: true }).click();
      const result = await created;
      expect(result.status(), await result.text()).toBe(201);
      expect(await result.json()).toMatchObject({
        project_id: second.projectID,
        slug: 'game-assets',
        owner: username,
        description: 'Repository description from the create form.',
        provisioning_state: 'active',
      });
      await expect(page).toHaveURL(new RegExp(`/${username}/game-assets$`));
    } finally {
      await Promise.all([context.close(), other.close()]);
    }
  });
}
