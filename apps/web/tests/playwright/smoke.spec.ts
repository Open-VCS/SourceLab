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
