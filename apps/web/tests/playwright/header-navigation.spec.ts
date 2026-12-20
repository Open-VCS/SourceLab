import { expect, type Page, test } from './fixture';

const brand = 'Advanced Renderer and Content Engineering';
const username = 'extremely-long-name-for-build-service';

async function openWorkspace(page: Page, allowRepositories = true) {
  await page.route('**/api/v1/auth/me', (route) => route.fulfill({
    json: { user: {
      id: '00000000-0000-4000-8000-000000000001',
      username, email: 'river@example.test',
    } },
  }));
  await page.route('**/api/v1/instance', (route) => route.fulfill({
    json: {
      name: brand, allow_public_registration: true,
      allow_user_repository_creation: allowRepositories,
      default_repository_visibility: 'private',
    },
  }));
  await page.goto('/dashboard');
  const header = page.getByRole('banner');
  await expect(header.getByRole('button', { name: `Account menu for ${username}` })).toBeVisible();
  await expect(header.getByRole('link', { name: `${brand} home` })).toBeVisible();
  await page.evaluate(() => document.fonts.ready);
  return header;
}

test('mobile navigation follows its trigger in the tab order and dismisses on exit', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  const header = await openWorkspace(page);
  const menu = header.getByRole('button', { name: 'Open menu', exact: true });
  const nav = header.getByRole('navigation', { name: 'Primary navigation' });
  await menu.press('Enter');
  for (const name of ['Home', 'Explore', 'Review requests']) {
    await page.keyboard.press('Tab');
    await expect(nav.getByRole('link', { name })).toBeFocused();
  }
  await page.keyboard.press('Escape');
  await expect(nav).toBeHidden();
  await expect(menu).toBeFocused();

  await menu.press('Space');
  await nav.getByRole('link', { name: 'Review requests' }).press('Tab');
  await expect(nav).toBeHidden();
  await expect(page.getByRole('button', { name: 'Your work', exact: true })).toBeFocused();
  await menu.click();
  await page.mouse.click(1, 1);
  await expect(nav).toBeHidden();
});

test('navigation does not reopen on a return to mobile or obscure search', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  const header = await openWorkspace(page);
  const menu = header.getByRole('button', { name: 'Open menu', exact: true });
  const nav = header.getByRole('navigation', { name: 'Primary navigation' });
  await menu.click();
  await expect(nav).toBeVisible();
  await page.setViewportSize({ width: 901, height: 844 });
  await expect(header.locator('[aria-controls="primary-navigation"]')).toHaveAttribute('aria-expanded', 'false');
  await expect(nav).toBeVisible();
  await page.setViewportSize({ width: 390, height: 844 });
  await expect(nav).toBeHidden();
  await menu.click();
  await header.getByRole('button', { name: 'Repository search' }).click();
  await expect(nav).toBeHidden();
  await expect(header.getByRole('searchbox')).toBeFocused();
  await header.getByRole('button', { name: 'Search repositories' }).press('Tab');
  await expect(header.getByRole('searchbox')).toBeHidden();
  await expect(header.getByRole('button', { name: 'Create', exact: true })).toBeFocused();
});

for (const width of [390, 1440]) {
  test(`Create uses the account menu keyboard controls at ${width}px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 844 });
    const header = await openWorkspace(page);
    const create = header.getByRole('button', { name: 'Create', exact: true });
    const first = header.getByRole('menuitem', { name: 'New repository' });
    const last = header.getByRole('menuitem', { name: 'New pull request' });
    await create.press('Enter');
    await expect(first).toBeFocused();
    // Clicking panel padding focuses the menu rather than a specific action.
    const panel = header.getByRole('menu', { name: 'Create' });
    await panel.click({ position: { x: 8, y: 8 } });
    await expect(panel).toBeFocused();
    await page.keyboard.press('ArrowUp');
    await expect(last).toBeFocused();
    await page.keyboard.press('Home');
    await expect(first).toBeFocused();
    await page.keyboard.press('ArrowDown');
    await expect(last).toBeFocused();
    await page.keyboard.press('ArrowDown');
    await expect(first).toBeFocused();
    await page.keyboard.press('End');
    await expect(last).toBeFocused();
    await page.keyboard.press('Home');
    await expect(first).toBeFocused();
    await page.keyboard.press('Escape');
    await expect(create).toBeFocused();
    await expect(first).toBeHidden();
    await create.press('ArrowUp');
    await expect(last).toBeFocused();
    await page.keyboard.press('Tab');
    await expect(first).toBeHidden();
    await expect(create).toHaveAttribute('aria-expanded', 'false');
    const next = width === 390
      ? header.getByRole('button', { name: /Account menu/ })
      : header.getByRole('link', { name: 'Review requests' });
    await expect(next).toBeFocused();
    await create.press('ArrowDown');
    await expect(first).toBeFocused();
    await page.keyboard.press('Shift+Tab');
    await expect(first).toBeHidden();
    await expect(header.getByRole('button', {
      name: width === 390 ? 'Repository search' : 'Search repositories',
    })).toBeFocused();
    await create.click();
    await page.mouse.click(1, 1);
    await expect(first).toBeHidden();
  });
}

test('anonymous navigation keeps registration policy and keyboard access on short screens', async ({ page }) => {
  await page.setViewportSize({ width: 320, height: 220 });
  await page.route('**/api/v1/instance', (route) => route.fulfill({
    json: { name: brand, allow_public_registration: false, default_repository_visibility: 'private' },
  }));
  await page.goto('/sign-in');
  const header = page.getByRole('banner');
  await expect(header.getByRole('link', { name: `${brand} home` })).toBeVisible();
  await header.getByRole('button', { name: 'Open menu' }).press('Enter');
  await expect(header.getByRole('button', { name: 'Create' })).toHaveCount(0);
  await expect(header.getByRole('link', { name: 'Register' })).toHaveCount(0);
  for (const name of ['Home', 'Explore', 'Sign in']) {
    await page.keyboard.press('Tab');
    const current = header.getByRole('link', { name, exact: true });
    await expect(current).toBeFocused();
    await expect(current).toBeInViewport();
  }
  await page.keyboard.press('Escape');
  await expect(header.getByRole('button', { name: 'Open menu' })).toBeFocused();
});

test('Create focuses only actions available to this account', async ({ page }) => {
  const header = await openWorkspace(page, false);
  await header.getByRole('button', { name: 'Create', exact: true }).press('Enter');
  await expect(header.getByRole('menuitem')).toHaveCount(1);
  await expect(header.getByRole('menuitem', { name: 'New pull request' })).toBeFocused();
});

for (const colorScheme of ['light', 'dark'] as const) {
  test(`long names leave room for navigation and search in ${colorScheme}`, async ({ page }) => {
    await page.emulateMedia({ colorScheme });
    const header = await openWorkspace(page);
    for (const width of [320, 390, 440, 441, 640, 641, 768, 900, 901, 1024, 1440]) {
      await page.setViewportSize({ width, height: 844 });
      const controls = header.locator('button:visible, a:visible, input:visible');
      const outside = await controls.evaluateAll((nodes) => nodes.filter((node) => {
        const { left, right } = node.getBoundingClientRect();
        return left < 0 || right > document.documentElement.clientWidth;
      }).map((node) => node.getAttribute('aria-label') || node.textContent));
      expect.soft(outside, `controls outside ${width}px`).toEqual([]);
      expect.soft(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
      const search = header.getByRole('searchbox');
      if (width <= 640) {
        await header.getByRole('button', { name: 'Repository search' }).press('Enter');
        await expect(search).toBeFocused();
        await search.press('Escape');
      } else {
        expect.soft((await search.boundingBox())?.width, `search at ${width}px`).toBeGreaterThanOrEqual(100);
      }
    }
  });
}
