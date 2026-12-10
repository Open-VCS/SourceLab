import { expect, test } from '@playwright/test';

for (const [width, height, colorScheme] of [[1440, 900, 'light'], [390, 740, 'dark'], [320, 460, 'light']] as const) {
  test(`production surface: missing routes center inside the app shell at ${width}px`, async ({ page }) => {
    await page.setViewportSize({ width, height });
    await page.emulateMedia({ colorScheme });
    await page.goto('/definitely-missing/route/with/no/page');

    const header = page.getByRole('banner');
    const footer = page.getByRole('contentinfo');
    const main = page.getByRole('main');
    const error = main.getByRole('region', { name: 'Page not found' });
    await expect(header.getByRole('link', { name: 'SourceLab home' })).toBeVisible();
    await expect(footer).toBeVisible();
    await expect(error.getByRole('heading', { name: 'Page not found' })).toBeVisible();
    await expect(error.getByText('404', { exact: true })).toBeVisible();

    const bounds = await main.boundingBox();
    const centered = await error.boundingBox();
    const bottom = await footer.boundingBox();
    const top = await header.boundingBox();
    if (!bounds || !centered || !bottom || !top) throw new Error('Missing app shell geometry');
    expect(Math.abs(bounds.x + bounds.width / 2 - centered.x - centered.width / 2)).toBeLessThan(2);
    expect(Math.abs(bounds.y + bounds.height / 2 - centered.y - centered.height / 2)).toBeLessThan(2);
    expect(bounds.y).toBeGreaterThanOrEqual(top.y + top.height - 1);
    expect(bottom.y).toBeGreaterThanOrEqual(bounds.y + bounds.height - 1);
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);

    await error.getByRole('link', { name: 'Go to home' }).press('Enter');
    await expect(page).toHaveURL(/\/$/);
    await expect(page.getByRole('heading', { name: 'Page not found' })).toHaveCount(0);
  });
}

test('real server: an authenticated session keeps its account navigation on a missing route', async ({ page, context, baseURL }, info) => {
  test.skip(info.project.name !== 'api', 'Requires a real SourceLab session.');
  if (!baseURL) throw new Error('SourceLab URL is required');
  const username = `error-shell-${Date.now().toString(36)}`;
  const registration = await context.request.post('/api/v1/auth/register', {
    headers: { Origin: baseURL },
    data: { username, email: `${username}@example.test`, password: 'disposable-centered-error-passphrase' },
  });
  expect(registration.status(), await registration.text()).toBe(201);
  await page.goto('/definitely-missing/route/with/no/page');
  await expect(page.getByRole('heading', { name: 'Page not found' })).toBeVisible();
  const account = page.getByRole('button', { name: `Account menu for ${username}` });
  await expect(account).toBeVisible();
  await expect(page.getByRole('link', { name: 'Sign in', exact: true })).toHaveCount(0);
  const identity = await context.request.get('/api/v1/auth/me');
  const { user } = await identity.json() as { user: { is_admin: boolean } };
  await account.click();
  const serverSettings = page.getByRole('menuitem', { name: 'Server settings', exact: true });
  if (user.is_admin) await expect(serverSettings).toHaveAttribute('href', '/admin/settings');
  else await expect(serverSettings).toHaveCount(0);
});
