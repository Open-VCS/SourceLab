import { expect, test } from '@playwright/test';

const longSlug = 'localization-cinematic-rendering-and-world-building-toolchain';
const secondSlug = 'rendering-toolchain';
const devices = [
  { width: 320, colorScheme: 'light' },
  { width: 320, colorScheme: 'dark' },
  { width: 390, colorScheme: 'light' },
  { width: 390, colorScheme: 'dark' },
] as const;

for (const { width, colorScheme } of devices) {
  test(`real server: long repository names fit at ${width}px (${colorScheme})`, async (
    { page, context, baseURL },
    info,
  ) => {
    test.skip(info.project.name !== 'api', 'Requires the real SourceLab application and stock Lore.');
    if (!baseURL) throw new Error('SourceLab URL is required');

    await page.setViewportSize({ width, height: 850 });
    await page.emulateMedia({ colorScheme });
    const unique = `${Date.now().toString(36)}-${width}-${colorScheme}`;
    const owner = `release-engineering-${unique}`;
    const register = await context.request.post('/api/v1/auth/register', {
      headers: { Origin: baseURL },
      data: {
        username: owner,
        email: `${owner}@example.test`,
        password: 'disposable-long-repository-passphrase',
      },
    });
    expect(register.status(), await register.text()).toBe(201);

    const csrf = (await context.cookies()).find(({ name }) => name === 'sourcelab_csrf')?.value;
    if (!csrf) throw new Error('Missing CSRF cookie after registration');
    const create = async (path: string, data: Record<string, string>) => {
      const result = await context.request.post(path, {
        headers: { Origin: baseURL, 'X-CSRF-Token': csrf },
        data,
      });
      expect(result.status(), await result.text()).toBe(201);
      return await result.json() as { id: string };
    };

    const org = await create('/api/v1/organisations', {
      name: 'Release Engineering',
      slug: `release-${unique}`,
    });
    const project = await create(`/api/v1/organisations/${org.id}/projects`, {
      name: 'Production Toolkit',
      slug: 'production-toolkit',
    });
    const api = `/api/v1/projects/${project.id}/repos`;
    const repo = await create(api, { slug: longSlug, visibility: 'private' });
    await create(api, { slug: secondSlug, visibility: 'private' });

    const documentFits = async () => {
      expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
    };
    await page.goto('/explore');
    const card = page.getByRole('link', { name: new RegExp(longSlug) });
    const name = card.getByRole('heading', { name: longSlug });
    const badge = card.getByText('private', { exact: true });
    await expect(name).toBeVisible();
    await expect(badge).toBeVisible();
    await expect(card).toHaveAttribute('href', `/${owner}/${longSlug}`);
    await documentFits();
    const cardBounds = await card.boundingBox();
    const nameBounds = await name.boundingBox();
    const badgeBounds = await badge.boundingBox();
    if (!cardBounds || !nameBounds || !badgeBounds) throw new Error('Missing repository card layout');
    expect(cardBounds.x + cardBounds.width).toBeLessThan(width);
    expect(nameBounds.x + nameBounds.width).toBeLessThan(badgeBounds.x);
    expect(badgeBounds.x + badgeBounds.width).toBeLessThan(cardBounds.x + cardBounds.width);
    await page.getByRole('searchbox', { name: 'Filter repositories' }).fill(secondSlug);
    await expect(name).toBeHidden();
    await expect(page.getByRole('heading', { name: secondSlug, exact: true })).toBeVisible();

    await page.goto('/dashboard/pulls/new');
    const select = page.getByRole('combobox', { name: 'Repository', exact: true });
    await expect(select.locator(`option[value="${repo.id}"]`)).toHaveText(`${owner}/${longSlug}`);
    await documentFits();
    const selectBounds = await select.boundingBox();
    if (!selectBounds) throw new Error('Missing repository picker layout');
    expect(selectBounds.x + selectBounds.width).toBeLessThan(width);
    await select.selectOption(repo.id);
    await expect(select).toHaveValue(repo.id);
    await expect(page.getByText(/Push two branches with commits/)).toBeVisible();
    await documentFits();
  });
}
