import { expect, test } from '@playwright/test';

test('production surface has a cinematic landing story', async ({ page }) => {
  if (test.info().project.name === 'actix') {
    const response = await page.goto('/health');
    expect(response?.headers()['content-type']).toContain('application/json');
    return;
  }
  await page.goto('/');
  await expect(page).toHaveTitle(/SourceLab/);
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('Source work, with its context intact.');
  await expect(page.getByText('The foundation')).toBeVisible();
  await expect(page.getByRole('heading', { name: 'The record is more than a list of files.' })).toBeVisible();
  await expect(page.getByRole('link', { name: /Explore repositories/ }).first()).toHaveAttribute('href', '/explore');
  await expect(page.getByRole('link', { name: /Create your account/ })).toHaveAttribute('href', '/register');
  await expect(page.getByRole('tab')).toHaveCount(0);
  await expect(page.locator('main')).not.toContainText(/sample|illustrative|preview-001|RuntimeStatus/i);
});

test('mobile shell makes no operational requests and closes its menu on navigation', async ({ page }) => {
  test.skip(test.info().project.name !== 'preview');
  const consoleErrors: string[] = [];
  page.on('console', (message) => {
    if (message.type() === 'error') consoleErrors.push(message.text());
  });
  const requests: string[] = [];
  await page.route('**/health', async (route) => {
    requests.push(new URL(route.request().url()).pathname);
    await route.fulfill({ json: { status: 'healthy', version: '0.1.0' } });
  });
  await page.route('**/ready', async (route) => {
    requests.push(new URL(route.request().url()).pathname);
    await route.fulfill({
      json: { status: 'healthy', version: '0.1.0', components: [{ name: 'database', status: 'ready' }] },
    });
  });
  await page.route('**/api/v1/auth/me**', async (route) => {
    await route.fulfill({
      status: 200,
      contentType: 'application/json',
      body: JSON.stringify({
        user: {
          id: '00000000-0000-4000-8000-000000000001',
          username: 'preview-user',
          email: 'preview@example.com',
        },
      }),
    });
  });
  await page.setViewportSize({ width: 375, height: 812 });
  await page.goto('/');
  await expect(page.locator('main')).toHaveCount(1);
  expect(requests).toEqual([]);

  const menu = page.getByRole('button', { name: 'Open menu' });
  await menu.focus();
  await menu.click();
  await expect(page.getByRole('button', { name: 'Close menu' })).toHaveAttribute('aria-expanded', 'true');
  await expect(page.getByRole('link', { name: 'Explore', exact: true })).toHaveAttribute('href', '/explore');
  await page.getByRole('link', { name: 'Explore', exact: true }).click();
  await expect(page).toHaveURL(/\/explore$/);
  await expect(page).toHaveTitle(/Explore/);
  await expect(page.getByRole('button', { name: 'Open menu' })).toHaveAttribute('aria-expanded', 'false');
  await page.goto('/register');
  await expect(page).toHaveTitle(/Register/);
  await expect(page.locator('main')).toHaveCount(1);
  await page.getByRole('button', { name: 'Open menu' }).click();
  await expect(page.getByRole('link', { name: 'Home', exact: true })).toHaveAttribute('href', '/');
  await expect(page.getByRole('link', { name: 'Explore' })).toHaveAttribute('href', '/explore');
  expect(consoleErrors).toEqual([]);
});

test('landing remains usable without runtime endpoints on mobile preview', async ({ page }) => {
  test.skip(test.info().project.name !== 'preview');
  let attempts = 0;
  await page.route('**/health', async (route) => {
    attempts += 1;
    await route.abort('failed');
  });
  await page.route('**/ready', async (route) => {
    attempts += 1;
    await route.abort('failed');
  });
  await page.setViewportSize({ width: 375, height: 812 });
  await page.goto('/');
  await expect(page.getByRole('heading', { level: 1 })).toBeVisible();
  expect(attempts).toBe(0);
});

test('landing does not depend on runtime payloads on mobile preview', async ({ page }) => {
  test.skip(test.info().project.name !== 'preview');
  await page.route('**/health', async (route) => {
    await route.fulfill({ json: { status: 'unknown' } });
  });
  await page.route('**/ready', async (route) => {
    await route.fulfill({ json: { status: 'healthy', version: '0.1.0', components: 'invalid' } });
  });
  await page.setViewportSize({ width: 375, height: 812 });
  await page.goto('/');
  await expect(page.getByRole('heading', { level: 1 })).toBeVisible();
});

test('landing holds its responsive composition at required widths', async ({ page }) => {
  test.skip(test.info().project.name !== 'preview');
  for (const width of [375, 768, 1280]) {
    await page.setViewportSize({ width, height: 900 });
    await page.goto('/');
    await expect(page.getByRole('heading', { level: 1 })).toBeVisible();
    await expect(page.getByRole('heading', { level: 1 })).toBeVisible();
    await page.screenshot({ path: `test-results/landing-visual/landing-${width}.png`, fullPage: true });
  }
});
