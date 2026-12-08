import { expect, test } from '@playwright/test';

const user = { id: '00000000-0000-4000-8000-000000000005', username: 'admin', email: 'admin@example.test', is_admin: true };

test('production surface saves backup scope, mode, time and destination separately', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  const entries = [
    { key: 'backups.enabled', label: 'Enable scheduled backups', type: 'boolean', value: false },
    { key: 'backups.scope', label: 'Backup scope', type: 'string', value: 'database', choices: ['database', 'full'] },
    { key: 'backups.mode', label: 'Backup mode', type: 'string', value: 'full', choices: ['full', 'incremental'] },
    { key: 'backups.daily_utc', label: 'Daily backup time (UTC)', type: 'string', value: '02:00' },
    { key: 'backups.destination', label: 'Backup destination', type: 'string', value: '.' },
  ].map((item) => ({
    section: 'backups', description: item.label, source: 'toml', editable: true,
    sensitive: false, restart_required: false, restart_pending: false, ...item,
  }));
  let saved = false;
  await page.route('**/api/v1/auth/me', (route) => route.fulfill({ json: { user } }));
  await page.route('**/api/v1/instance', (route) => route.fulfill({
    json: { name: 'SourceLab', allow_public_registration: false, default_repository_visibility: 'private' },
  }));
  await page.route('**/api/v1/admin/configuration', (route) => {
    if (route.request().method() === 'PATCH') {
      expect(route.request().postDataJSON()).toEqual({ revision: 'initial', changes: {
        'backups.enabled': true, 'backups.scope': 'full', 'backups.mode': 'incremental',
        'backups.daily_utc': '04:30', 'backups.destination': 'daily',
      } });
      saved = true;
      return route.fulfill({ json: { revision: 'saved', settings: entries.map((entry) => ({
        ...entry, value: ({ 'backups.enabled': true, 'backups.scope': 'full', 'backups.mode': 'incremental',
          'backups.daily_utc': '04:30', 'backups.destination': 'daily' } as Record<string, string | boolean>)[entry.key],
      })) } });
    }
    return route.fulfill({ json: { revision: 'initial', settings: entries } });
  });
  await page.route('**/api/v1/admin/backups', (route) => route.fulfill({ json: {
    enabled: saved, scope: saved ? 'full' : 'database', mode: saved ? 'incremental' : 'full',
    runner: saved ? 'offline_host' : 'online', result: 'never', next_run_at: saved ? '2027-01-06T04:30:00Z' : null,
  } }));
  await page.goto('/admin/settings');
  const status = page.getByRole('region', { name: 'Backup status' });
  await expect(status.getByText('Disabled', { exact: true })).toBeVisible();
  await page.getByLabel('Enable scheduled backups').check();
  await page.getByLabel('Backup scope').selectOption('full');
  await page.getByLabel('Backup mode').selectOption('incremental');
  await page.getByLabel('Daily backup time (UTC)').fill('04:30');
  await page.getByLabel('Backup destination').fill('daily');
  await page.getByRole('button', { name: 'Save changes' }).click();
  await expect(status.getByText('Host scheduler (SourceLab stopped)')).toBeVisible();
  await expect(status.getByText('Incremental (restic)', { exact: true })).toBeVisible();
  await expect(status.getByText('A host scheduler must be configured.', { exact: false })).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(390);
});
