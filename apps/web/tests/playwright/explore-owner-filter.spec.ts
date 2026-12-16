import { expect, test } from './fixture';

const owner = 'release-engineering';
const longSlug = 'localization-cinematic-rendering-and-world-building-toolchain';
const otherSlug = 'renderer-tools';
const repository = {
  id: '00000000-0000-4000-8000-000000000042', project_id: '00000000-0000-4000-8000-000000000043',
  owner, slug: longSlug, description: '', visibility: 'private', archived: false,
  issues_enabled: true, pulls_enabled: true, provisioning_state: 'active',
  lore_remote_name: `${owner}/${longSlug}`, lore_remote_url: null, created_at: '2026-12-01T00:00:00Z',
};
const otherRepository = {
  ...repository, id: '00000000-0000-4000-8000-000000000044', owner: 'tools-team', slug: otherSlug,
  lore_remote_name: `tools-team/${otherSlug}`, visibility: 'public',
};

for (const [width, colorScheme] of [[320, 'dark'], [390, 'light'], [1440, 'light']] as const) {
  test(`Explore clears its owner filter when navigation drops the owner at ${width}px`, async ({ page }, info) => {
    test.skip(info.project.name !== 'preview', 'Uses a compiled frontend with a controlled accessible repository list.');
    await page.setViewportSize({ width, height: 760 });
    await page.emulateMedia({ colorScheme });
    await page.route('**/api/v1/auth/me', (route) => route.fulfill({ json: { user: {
      id: '00000000-0000-4000-8000-000000000045', username: 'river', email: 'river@example.test',
    } } }));
    await page.route('**/api/v1/user/repos', (route) => {
      expect(route.request().method()).toBe('GET');
      return route.fulfill({ json: [repository, otherRepository] });
    });

    await page.goto(`/explore?owner=${owner}`);
    const filter = page.getByRole('searchbox', { name: 'Filter repositories' });
    const owned = page.getByRole('heading', { name: longSlug, exact: true });
    const other = page.getByRole('heading', { name: otherSlug, exact: true });
    await expect(filter).toHaveValue(owner);
    await expect(owned).toBeVisible();
    await expect(other).toBeHidden();

    const menu = page.locator('button[aria-controls="primary-navigation"]');
    if (await menu.isVisible()) await menu.press('Enter');
    await page.getByRole('navigation', { name: 'Primary navigation' }).getByRole('link', { name: 'Explore', exact: true }).press('Enter');
    await expect(page).toHaveURL(/\/explore\/?$/);
    await expect(filter).toHaveValue('');
    await expect(owned).toBeVisible();
    await expect(other).toBeVisible();

    await page.goBack();
    await expect(page).toHaveURL(new RegExp(`[?&]owner=${owner}$`));
    await expect(filter).toHaveValue(owner);
    await expect(owned).toBeVisible();
    await expect(other).toBeHidden();

    await page.goForward();
    await expect(page).toHaveURL(/\/explore\/?$/);
    await expect(filter).toHaveValue('');
    await expect(owned).toBeVisible();
    await expect(other).toBeVisible();
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);

    await filter.fill('no-such-repo');
    await expect(page.getByRole('status')).toHaveText('No repositories match “no-such-repo”.');
    await expect(filter).toBeFocused();
    await filter.fill(otherSlug);
    await expect(other).toBeVisible();
    await expect(owned).toBeHidden();
    await expect(filter).toBeFocused();
  });
}
