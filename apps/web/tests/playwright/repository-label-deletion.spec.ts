import { expect, test } from './fixture';

const repository = {
  id: '00000000-0000-4000-8000-000000000051',
  project_id: '00000000-0000-4000-8000-000000000052',
  owner: 'river', slug: 'renderer', description: '', visibility: 'private',
  archived: false, issues_enabled: true, pulls_enabled: true, provisioning_state: 'active',
  lore_remote_name: 'river/renderer', lore_remote_url: null, created_at: '2026-12-01T00:00:00Z',
};
const owner = { id: '00000000-0000-4000-8000-000000000053', username: repository.owner, email: 'river@example.test' };
const label = {
  id: '00000000-0000-4000-8000-000000000054', repository_id: repository.id,
  name: 'Needs review', description: '', color: '#1f6feb', created_at: repository.created_at,
};

for (const [width, colorScheme] of [[320, 'dark'], [1440, 'light']] as const) {
  test(`repository label deletion requires confirmation and preserves the row on failure at ${width}px`, async ({ page, context, baseURL }) => {
    if (!baseURL) throw Error('Preview URL is required');
    await page.setViewportSize({ width, height: 900 });
    await page.emulateMedia({ colorScheme });
    await context.addCookies([{ name: 'sourcelab_csrf', value: 'label-fixture', url: baseURL }]);

    const path = `/${repository.owner}/${repository.slug}`;
    const resource = `**/api/v1/repos/${repository.id}`;
    await page.route('**/api/v1/auth/me', (route) => route.fulfill({ json: { user: owner } }));
    await page.route(`**/api/v1/repos/by-path${path}`, (route) => route.fulfill({ json: repository }));
    await page.route(`${resource}/permissions`, (route) => route.fulfill({ json: {
      can_view: true, can_write: true, can_admin: true, can_create_issue: true,
      archived: false, issues_enabled: true, pulls_enabled: true,
    } }));
    await page.route(`${resource}/settings?include_storage=false`, (route) => route.fulfill({ json: {
      repository, owner, collaborators: [], default_branch_supported: false,
      storage: { storage_bytes: 0, revision_count: 0, latest_revision: '', stats_available: false },
    } }));

    let deleted = false;
    let attempts = 0;
    let holdDelete = false;
    const firstDelete = Promise.withResolvers<void>();
    await page.route(`${resource}/labels`, (route) => route.fulfill({ json: deleted ? [] : [label] }));
    await page.route(`${resource}/labels/${label.id}`, async (route) => {
      expect(route.request().method()).toBe('DELETE');
      expect(route.request().headers()['x-csrf-token']).toBe('label-fixture');
      if (++attempts === 1) {
        if (holdDelete) await firstDelete.promise;
        return route.fulfill({ status: 503, json: { error: 'Service unavailable. Try again.' } });
      }
      deleted = true;
      return route.fulfill({ status: 204 });
    });

    await page.goto(`${path}/settings/labels`);
    const region = page.getByRole('region', { name: 'Repository labels' });
    const row = region.getByRole('row', { name: /Needs review/ });
    const trigger = row.getByRole('button', { name: 'Delete', exact: true });
    const dialog = page.getByRole('dialog', { name: 'Delete label' });
    const cancel = dialog.getByRole('button', { name: 'Cancel' });
    const confirm = dialog.getByRole('button', { name: 'Delete label' });

    for (const dismissal of ['cancel', 'escape', 'backdrop']) {
      await trigger.click();
      await expect(cancel).toBeFocused();
      expect(attempts).toBe(0);
      await expect(dialog).toHaveAccessibleDescription(/Needs review.*all issues/);
      if (dismissal === 'cancel') await cancel.click();
      else if (dismissal === 'escape') await page.keyboard.press('Escape');
      else await page.mouse.click(3, 3);
      await expect(dialog).toBeHidden();
      await expect(trigger).toBeFocused();
      expect(attempts).toBe(0);
    }

    await trigger.click();
    holdDelete = true;
    await confirm.click();
    try {
      await expect(dialog.getByRole('button', { name: 'Deleting…' })).toBeDisabled();
      await page.keyboard.press('Escape');
      await page.mouse.click(3, 3);
      await expect(dialog).toBeVisible();
      expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
    } finally {
      firstDelete.resolve();
    }
    await expect(dialog.getByRole('alert')).toHaveText('Service unavailable. Try again.');
    await expect(cancel).toBeFocused();
    await expect(confirm).toBeEnabled();
    await confirm.click();
    await expect(dialog).toBeHidden();
    await expect(region.getByRole('status')).toHaveText('Deleted label Needs review.');
    await expect(region.getByRole('textbox', { name: 'Name', exact: true })).toBeFocused();
    await expect(row).toHaveCount(0);
    expect(attempts).toBe(2);
    await page.reload();
    await expect(region.getByText('No labels yet.')).toBeVisible();
  });
}
