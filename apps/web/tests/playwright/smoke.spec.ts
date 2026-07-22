import { expect, test } from '@playwright/test';

test('production surface has a document title', async ({ page }) => {
  if (test.info().project.name === 'actix') {
    const response = await page.goto('/health');
    expect(response?.headers()['content-type']).toContain('application/json');
    return;
  }
  await page.goto('/');
  await expect(page).toHaveTitle(/SourceLab/);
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
  await page.route('**/explore', async (route) => {
    await route.fulfill({ contentType: 'text/html', body: '<!doctype html><title>Explore fallback</title>' });
  });

  await page.setViewportSize({ width: 375, height: 812 });
  await page.goto('/');
  await expect(page.getByRole('status')).toContainText('Runtime ready');
  expect(requests).toEqual(expect.arrayContaining(['/health', '/ready']));
  expect(requests.some((path) => path.startsWith('/api'))).toBe(false);

  const menu = page.getByRole('button', { name: 'Open menu' });
  await menu.focus();
  await menu.click();
  await expect(page.getByRole('button', { name: 'Close menu' })).toHaveAttribute('aria-expanded', 'true');
  await expect(page.getByRole('link', { name: 'Explore' })).toHaveAttribute('href', '/explore');
  await page.getByRole('link', { name: 'Explore' }).click();
  await expect(page).toHaveURL(/\/explore$/);
  expect(consoleErrors).toEqual([]);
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
