import { expect, type Page, test } from '@playwright/test';

const repoId = '00000000-0000-4000-8000-000000000042';
const userId = '00000000-0000-4000-8000-000000000045';
const path = '/river/renderer/audit-log';
const stamp = '2026-12-07T18:20:30.000000001Z';

async function repositoryRoutes(page: Page, canAdmin: boolean) {
  await page.route('**/api/v1/instance', (route) => route.fulfill({ json: {
    name: 'VersionLab', allow_public_registration: true, default_repository_visibility: 'private',
  } }));
  await page.route(`**/api/v1/repos/${repoId}/open-counts`, (route) =>
    route.fulfill({ json: { open_issues: 0, open_pull_requests: 0 } }),
  );
  await page.route('**/api/v1/auth/me', (route) =>
    route.fulfill({ json: { user: { id: userId, username: 'river', email: 'river@example.test' } } }),
  );
  await page.route('**/api/v1/repos/by-path/river/renderer', (route) =>
    route.fulfill({ json: {
      id: repoId, project_id: '00000000-0000-4000-8000-000000000043', owner: 'river', slug: 'renderer',
      description: '', visibility: 'private', archived: false, issues_enabled: true, pulls_enabled: true,
      provisioning_state: 'active', lore_remote_name: 'river/renderer', lore_remote_url: null, created_at: stamp,
    } }),
  );
  await page.route(`**/api/v1/repos/${repoId}/permissions`, (route) =>
    route.fulfill({ json: { can_view: true, can_write: canAdmin, can_admin: canAdmin, can_create_issue: true,
      archived: false, issues_enabled: true, pulls_enabled: true } }),
  );
}

test('production surface renders and pages the repository audit log at a mobile width', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await repositoryRoutes(page, true);
  const requests: string[] = [];
  await page.route(`**/api/v1/repos/${repoId}/audit-log?*`, (route) => {
    const offset = new URL(route.request().url()).searchParams.get('offset') ?? '';
    requests.push(offset);
    return route.fulfill({ json: { items: [{
      id: '00000000-0000-4000-8000-000000000047', actor_id: userId,
      actor: offset === '25' ? '' : 'river',
      action: offset === '25' ? 'archive' : 'revoke_access_token', occurred_at: stamp,
    }], next_offset: offset === '25' ? null : 25 } });
  });
  await page.goto(path);
  await expect(page.getByRole('heading', { name: 'Audit log' })).toBeVisible();
  await expect(page.getByText('Revoked a repository access token')).toBeVisible();
  await expect(page.locator('time')).toHaveAttribute('datetime', stamp);
  await expect(page.getByText('Revoked a repository access token')).toBeInViewport();
  await page.getByRole('link', { name: 'Older events' }).click();
  await expect(page.getByText('Archived the repository')).toBeVisible();
  await expect(page.getByText('Deleted account')).toBeVisible();
  await page.getByRole('link', { name: 'Newer events' }).click();
  await expect(page.getByText('Revoked a repository access token')).toBeVisible();
  expect(requests).toEqual(['0', '25', '0']);
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(390);
});

test('production surface does not read the audit log without repository administration permission', async ({ page }) => {
  await repositoryRoutes(page, false);
  let auditRequests = 0;
  await page.route(`**/api/v1/repos/${repoId}/audit-log?*`, (route) => {
    auditRequests++;
    return route.fulfill({ status: 403, json: { error: 'not allowed' } });
  });
  await page.goto(path);
  await expect(page.getByRole('alert')).toContainText('Only repository administrators can view the audit log.');
  expect(auditRequests).toBe(0);
});
