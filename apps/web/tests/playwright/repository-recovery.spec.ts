import { expect, test } from '@playwright/test';

const repositoryID = '00000000-0000-4000-8000-000000000042';
const path = '/river/slow-repository';

test('production surface stops waiting for stalled repository metadata and allows retry', async ({ page }) => {
  test.setTimeout(35_000);
  await page.route('**/api/v1/auth/me', (route) => route.fulfill({ status: 401, json: { error: 'Not signed in' } }));
  await page.route('**/api/v1/instance', (route) => route.fulfill({
    json: { name: 'VersionLab', allow_public_registration: true, default_repository_visibility: 'private' },
  }));
  await page.route(`**/api/v1/repos/${repositoryID}/**`, (route) => route.fulfill({ status: 404, json: { error: 'Not found' } }));
  await page.route(`**/api/v1/repos/by-path${path}`, async (route) => {
    await route.fulfill({ json: {
      id: repositoryID,
      project_id: '00000000-0000-4000-8000-000000000043',
      owner: 'river',
      slug: 'slow-repository',
      description: 'Retry fixture',
      visibility: 'public',
      archived: false,
      issues_enabled: false,
      pulls_enabled: false,
      provisioning_state: 'active',
      lore_remote_name: 'slow-repository',
      lore_remote_url: null,
      created_at: '2026-01-01T00:00:00Z',
    } });
  });
  const stalled = new Promise<void>((resolve) => {
    page.on('requestfailed', (request) => {
      if (new URL(request.url()).pathname === `/api/v1/repos/by-path${path}`) resolve();
    });
  });
  await page.route(`**/api/v1/repos/by-path${path}`, async (route) => {
    await stalled;
    await route.abort().catch(() => { /* The client already aborted its timed-out lookup. */ });
  }, { times: 1 });

  await page.goto(path);
  await expect(page.getByText('Loading repository…', { exact: true })).toBeVisible();
  await expect(page.getByRole('heading', { name: 'Repository lookup timed out' })).toBeVisible({ timeout: 18_000 });
  await page.getByRole('button', { name: 'Try again' }).click();
  await expect(page.getByRole('heading', { name: 'slow-repository' })).toBeVisible();
});
