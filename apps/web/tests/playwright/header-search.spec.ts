import { expect, test } from '@playwright/test';

const viewports = [320, 390, 1440] as const;
const themes = ['light', 'dark'] as const;

for (const width of viewports) {
  for (const colorScheme of themes) {
    test(`real server: header search keeps working at ${width}px in ${colorScheme}`, async (
      { page, context, baseURL },
      info,
    ) => {
      test.skip(info.project.name !== 'api', 'Requires a real SourceLab server and stock Lore.');
      if (!baseURL) throw new Error('SourceLab URL is required');
      await page.setViewportSize({ width, height: 850 });
      await page.emulateMedia({ colorScheme });

      const tag = `${Date.now().toString(36)}-${width}-${colorScheme}`;
      const owner = `search-${tag}`;
      const slug = 'aurora-rendering-kit';
      const registration = await context.request.post('/api/v1/auth/register', {
        headers: { Origin: baseURL },
        data: {
          username: owner,
          email: `${owner}@example.test`,
          password: 'disposable-header-search-passphrase',
        },
      });
      expect(registration.status(), await registration.text()).toBe(201);
      const csrf = (await context.cookies()).find(({ name }) => name === 'sourcelab_csrf')?.value;
      if (!csrf) throw new Error('Missing CSRF cookie after registration');
      const create = async (path: string, data: Record<string, string>) => {
        const response = await context.request.post(path, {
          headers: { Origin: baseURL, 'X-CSRF-Token': csrf },
          data,
        });
        expect(response.status(), await response.text()).toBe(201);
        return await response.json() as { id: string };
      };
      const org = await create('/api/v1/organisations', { slug: `org-${tag}`, name: 'Search test studio' });
      const project = await create(`/api/v1/organisations/${org.id}/projects`, {
        slug: 'aurora',
        name: 'Aurora',
      });
      await create(`/api/v1/projects/${project.id}/repos`, { slug, visibility: 'private' });
      await page.goto('/dashboard');
      const header = page.getByRole('banner');
      const trigger = header.getByRole('button', { name: 'Repository search', exact: true });
      const input = header.getByRole('searchbox', { name: 'Search repositories' });
      const nav = header.getByRole('navigation', { name: 'Primary navigation' });

      if (width < 641) {
        await expect(trigger).toBeVisible();
        await expect(trigger).toHaveAttribute('aria-expanded', 'false');
        await expect(input).toBeHidden();
        await trigger.press('Enter');
        await expect(input).toBeFocused();
        const box = await input.boundingBox();
        if (!box) throw new Error('Search input has no layout');
        expect(box.width).toBeGreaterThan(width * 0.65);
        expect(box.x).toBeGreaterThanOrEqual(0);
        expect(box.x + box.width).toBeLessThan(width);
        await input.fill(slug);
        await input.press('Escape');
        await expect(input).toBeHidden();
        await expect(trigger).toBeFocused();
        await header.getByRole('button', { name: 'Open menu', exact: true }).click();
        await expect(nav).toBeVisible();
        await trigger.click();
        await expect(nav).toBeHidden();
        await expect(input).toBeFocused();
        await expect(input).toHaveValue(slug);
      } else {
        await expect(trigger).toBeHidden();
        await expect(input).toBeVisible();
        await input.fill(slug);
      }

      expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
      await input.press('Enter');
      await expect(page).toHaveURL(new RegExp(`/search\\?q=${slug}$`));
      const result = page.getByRole('main').getByRole('link', { name: `${owner}/${slug}` });
      await expect(result).toHaveAttribute('href', `/${owner}/${slug}`);
      if (width < 641) await expect(input).toBeHidden();
      expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
    });
  }
}
