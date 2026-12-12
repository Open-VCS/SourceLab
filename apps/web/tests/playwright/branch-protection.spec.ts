import { expect, test } from '@playwright/test';

const repo = '00000000-0000-4000-8000-000000000042';
const branch = { id: 'a'.repeat(32), name: 'main', category: '', revision: '1'.repeat(64), current: false };
const route = '/river/renderer/branches';

test('production surface manages verified native branch protection on mobile', async ({ page, context, baseURL }) => {
  if (!baseURL) throw new Error('Preview URL is required');
  await page.setViewportSize({ width: 390, height: 850 });
  await page.emulateMedia({ colorScheme: 'dark' });
  await context.addCookies([{ name: 'versionlab_csrf', value: 'protection-csrf', url: baseURL }]);
  let admin = true;
  let nativeProtection: boolean | null = false;
  let attempts = 0;
  await page.route('**/api/v1/auth/me', (r) => r.fulfill({ json: { user: {
    id: '00000000-0000-4000-8000-000000000045', username: 'river', email: 'river@example.test',
  } } }));
  await page.route('**/api/v1/instance', (r) => r.fulfill({ json: {
    name: 'VersionLab', default_repository_visibility: 'private', allow_public_registration: true,
  } }));
  await page.route(`**/api/v1/repos/${repo}/open-counts`, (r) => r.fulfill({ json: { open_issues: 0, open_pull_requests: 0 } }));
  await page.route('**/api/v1/repos/by-path/river/renderer', (r) => r.fulfill({ json: {
    id: repo, project_id: '00000000-0000-4000-8000-000000000043', owner: 'river', slug: 'renderer', description: '',
    visibility: 'private', archived: false, issues_enabled: true, pulls_enabled: true, provisioning_state: 'active',
    lore_remote_name: 'river/renderer', lore_remote_url: null, created_at: '2025-12-01T00:00:00Z',
  } }));
  await page.route(`**/api/v1/repos/${repo}/permissions`, (r) => r.fulfill({ json: {
    can_view: true, can_write: true, can_admin: admin, can_create_issue: true, archived: false, issues_enabled: true, pulls_enabled: true,
  } }));
  await page.route(`**/api/v1/repos/${repo}/branch-catalog`, (r) => r.fulfill({
    json: { branches: [branch], default_id: branch.id, can_publish: true },
  }));
  await page.route(`**/branches/${branch.id}/tip?*`, (r) => r.fulfill({ json: { revision: branch.revision, summary: 'Pinned revision', committed_at: '' } }));
  await page.route(`**/branches/${branch.id}/actions?*`, (r) => r.fulfill({ json: { counts: null, protected: nativeProtection } }));
  await page.route(`**/branches/${branch.id}/protection`, (r) => {
    expect(r.request().method()).toBe('PUT');
    expect(r.request().headers()['x-csrf-token']).toBe('protection-csrf');
    const next = !nativeProtection;
    expect(r.request().postDataJSON()).toEqual({
      expected_protected: nativeProtection, protected: next, revision: branch.revision, confirm_unprotect: !next,
    });
    attempts++;
    if (attempts === 2) return r.fulfill({ status: 409, json: { error: 'Lore did not accept the protection change; check native permissions and refresh' } });
    nativeProtection = next;
    return r.fulfill({ json: { protected: nativeProtection } });
  });

  await page.goto(route);
  const active = page.getByRole('region', { name: 'Active branches' });
  const menu = active.getByText('⋮', { exact: true });
  await menu.click();
  await active.getByRole('button', { name: 'Protect branch', exact: true }).click();
  const protect = page.getByRole('dialog', { name: 'Protect this branch?' });
  await expect(protect.getByRole('button', { name: 'Cancel' })).toBeFocused();
  await protect.getByRole('button', { name: 'Protect branch', exact: true }).click();
  await expect(active.getByText('Protected', { exact: true })).toBeVisible();

  async function openRemoval() {
    await menu.click();
    await active.getByRole('button', { name: 'Remove native protection', exact: true }).click();
  }
  await openRemoval();
  const remove = page.getByRole('dialog', { name: 'Remove native protection?' });
  await expect(remove).toContainText('push directly to');
  await remove.getByRole('button', { name: 'Cancel' }).click();
  expect(attempts).toBe(1);
  await openRemoval();
  await remove.getByRole('button', { name: 'Confirm removal' }).click();
  await expect(remove.getByRole('alert')).toContainText('check native permissions');
  expect(nativeProtection).toBe(true);
  await remove.getByRole('button', { name: 'Confirm removal' }).click();
  await expect(active.getByText('Protected', { exact: true })).toHaveCount(0);
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(390);

  admin = false;
  await page.reload();
  await menu.click();
  await expect(active.getByRole('button', { name: 'Protect branch', exact: true })).toHaveCount(0);
  admin = true;
  nativeProtection = null;
  await page.reload();
  await expect(active.getByText('Protection unavailable', { exact: true })).toBeVisible();
  await menu.click();
  await expect(active.getByRole('button', { name: /protect/i })).toHaveCount(0);
  expect(attempts).toBe(3);
});
