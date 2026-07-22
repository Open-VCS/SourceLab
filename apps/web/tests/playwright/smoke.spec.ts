import { expect, test } from '@playwright/test';

test('production surface has a document title', async ({ page }) => {
  if (test.info().project.name === 'actix') {
    const response = await page.goto('/health');
    expect(response?.headers()['content-type']).toContain('application/json');
    return;
  }
  await page.goto('/');
  await expect(page).toHaveTitle(/SourceLab/);
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('A forge for Lore repositories.');
  await expect(page.getByText('sample /', { exact: true })).toBeVisible();
  await expect(page.getByRole('heading', { name: 'field-notes' })).toBeVisible();
  await expect(page.getByText('Illustrative sample · field notes')).toBeVisible();
  await expect(page.getByText('sourcelab/sourcelab', { exact: true })).toHaveCount(0);
  await expect(page.getByRole('link', { name: /View the repository preview/ })).toHaveAttribute('href', '#repository-preview');
  await expect(page.locator('main').getByRole('link', { name: /Create an account|Sign in/ })).toHaveCount(0);
});

test('mobile shell serves exact runtime endpoints and closes its menu on navigation', async ({ page }) => {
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
  await page.setViewportSize({ width: 375, height: 812 });
  await page.goto('/');
  await expect(page.getByRole('status')).toContainText('Runtime ready');
  await expect(page.locator('main')).toHaveCount(1);
  expect(requests).toEqual(expect.arrayContaining(['/health', '/ready']));
  expect(requests.some((path) => path.startsWith('/api'))).toBe(false);

  const menu = page.getByRole('button', { name: 'Open menu' });
  await menu.focus();
  await menu.click();
  await expect(page.getByRole('button', { name: 'Close menu' })).toHaveAttribute('aria-expanded', 'true');
  await expect(page.getByRole('link', { name: 'Explore' })).toHaveAttribute('href', '/explore');
  await page.getByRole('link', { name: 'Explore' }).click();
  await expect(page).toHaveURL(/\/explore$/);
  await expect(page).toHaveTitle(/Explore/);
  await page.goto('/sourcelab/sourcelab');
  await expect(page).toHaveTitle(/sourcelab\/sourcelab/);
  await expect(page.locator('main')).toHaveCount(1);
  await page.getByRole('button', { name: 'Open menu' }).click();
  await expect(page.getByRole('link', { name: 'Home', exact: true })).toHaveAttribute('href', '/');
  await expect(page.getByRole('link', { name: 'Explore' })).toHaveAttribute('href', '/explore');
  expect(consoleErrors.filter((error) => !error.includes('401 (Unauthorized)'))).toEqual([]);
});

test('runtime failure exposes a retry action on mobile preview', async ({ page }) => {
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
  await expect(page.getByRole('status')).toContainText('Runtime unavailable');
  await expect(page.getByRole('button', { name: 'Retry' })).toBeEnabled();
  await page.getByRole('button', { name: 'Retry' }).click();
  await expect.poll(() => attempts).toBeGreaterThanOrEqual(4);
});

test('malformed runtime payload exposes an unavailable status on mobile preview', async ({ page }) => {
  test.skip(test.info().project.name !== 'preview');
  await page.route('**/health', async (route) => {
    await route.fulfill({ json: { status: 'unknown' } });
  });
  await page.route('**/ready', async (route) => {
    await route.fulfill({ json: { status: 'healthy', version: '0.1.0', components: 'invalid' } });
  });
  await page.setViewportSize({ width: 375, height: 812 });
  await page.goto('/');
  await expect(page.getByRole('status')).toContainText('Runtime unavailable');
  await expect(page.getByRole('button', { name: 'Retry' })).toBeEnabled();
});
