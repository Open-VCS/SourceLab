import { expect, test } from './fixture';

const user = { id: '00000000-0000-4000-8000-000000000005', username: 'admin', email: 'admin@example.test', is_admin: true };

test('production surface saves backup scope, mode, time, retention and destination', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  const entries = [
    { key: 'backups.enabled', label: 'Enable additional scheduled backups', type: 'boolean', value: false },
    { key: 'backups.scope', label: 'Backup scope', type: 'string', value: 'database', choices: ['database', 'full'] },
    { key: 'backups.mode', label: 'Backup mode', type: 'string', value: 'full', choices: ['full', 'incremental'] },
    { key: 'backups.full_compression', label: 'Full archive format', type: 'string', value: 'gzip', choices: ['gzip', 'xz'] },
    { key: 'backups.full_compression_level', label: 'Full archive compression preset', type: 'string', value: 'balanced', choices: ['fast', 'balanced', 'maximum'] },
    { key: 'backups.full_keep', label: 'Full archives to keep', type: 'integer', value: 0 },
    { key: 'backups.frequency', label: 'Backup frequency', type: 'string', value: 'daily', choices: ['daily', 'weekly', 'monthly'] },
    { key: 'backups.month_day', label: 'Monthly backup day', type: 'integer', value: 1 },
    { key: 'backups.weekday', label: 'Weekly backup day', type: 'string', value: 'sunday', choices: ['sunday', 'monday'] },
    { key: 'backups.daily_utc', label: 'Backup time (UTC)', type: 'string', value: '02:00' },
    { key: 'backups.destination', label: 'Backup destination', type: 'string', value: '.' },
  ].map((item) => ({
    section: 'backups', description: item.label, source: 'toml', editable: true,
    sensitive: false, restart_required: false, restart_pending: false, ...item,
  }));
  let saved = false;
  let completeStatusCheck = () => {};
  const statusCheck = new Promise<void>((resolve) => { completeStatusCheck = resolve; });
  await page.route('**/api/v1/auth/me', (route) => route.fulfill({ json: { user } }));
  await page.route('**/api/v1/instance', (route) => route.fulfill({
    json: { name: 'SourceLab', allow_public_registration: false, default_repository_visibility: 'private' },
  }));
  await page.route('**/api/v1/admin/configuration', (route) => {
    if (route.request().method() === 'PATCH') {
      expect(route.request().postDataJSON()).toEqual({ revision: 'initial', changes: {
        'backups.enabled': true, 'backups.scope': 'full', 'backups.mode': 'incremental',
        'backups.daily_utc': '04:30', 'backups.frequency': 'weekly', 'backups.weekday': 'monday', 'backups.destination': 'daily', 'backups.full_keep': 7,
        'backups.full_compression': 'xz', 'backups.full_compression_level': 'maximum',
      } });
      saved = true;
      return route.fulfill({ json: { revision: 'saved', settings: entries.map((entry) => ({
        ...entry, value: ({ 'backups.enabled': true, 'backups.scope': 'full', 'backups.mode': 'incremental',
          'backups.daily_utc': '04:30', 'backups.frequency': 'weekly', 'backups.weekday': 'monday', 'backups.destination': 'daily', 'backups.full_keep': 7, 'backups.full_compression': 'xz',
          'backups.full_compression_level': 'maximum' } as Record<string, string | boolean | number>)[entry.key] ?? entry.value,
      })) } });
    }
    return route.fulfill({ json: { revision: 'initial', settings: entries } });
  });
  await page.route('**/api/v1/admin/backups', async (route) => {
    if (saved) await statusCheck;
    return route.fulfill({ json: {
      enabled: saved, scope: saved ? 'full' : 'database', mode: saved ? 'incremental' : 'full',
      runner: saved ? 'offline_host' : 'online', result: 'never', next_run_at: saved ? '2027-01-04T04:30:00Z' : null,
    } });
  });
  await page.goto('/admin/settings?section=backups');
  const status = page.getByRole('region', { name: 'Backup status' });
  await expect(status.getByText('Disabled', { exact: true })).toBeVisible();
  await page.getByLabel('Enable additional scheduled backups').check();
  await page.getByLabel('Backup scope').selectOption('full');
  await page.getByLabel('Backup mode').selectOption('incremental');
  await expect(page.getByLabel('Weekly backup day')).toHaveCount(0);
  await page.getByLabel('Backup frequency').selectOption('monthly');
  await expect(page.getByLabel('Monthly backup day')).toBeVisible();
  await page.getByLabel('Backup frequency').selectOption('weekly');
  await expect(page.getByLabel('Monthly backup day')).toHaveCount(0);
  await page.getByLabel('Weekly backup day').selectOption('monday');
  await page.getByLabel('Backup time (UTC)').fill('04:30');
  await expect(status.getByText('Full archive (compressed tar)', { exact: true })).toBeVisible();
  await page.getByLabel('Full archive format').selectOption({ label: 'XZ (.tar.xz)' });
  await page.getByLabel('Full archive compression preset').selectOption({ label: 'Maximum' });
  await page.getByLabel('Full archives to keep').fill('7');
  await page.getByLabel('Backup destination').fill('daily');
  await page.getByRole('button', { name: 'Save changes' }).click();
  await expect(page.getByLabel('Full archives to keep')).toHaveValue('7');
  try {
    await expect(status).toHaveAttribute('aria-busy', 'true');
    await expect(status.getByText('Checking backup status…')).toBeVisible();
    await expect(status.getByText('Disabled', { exact: true })).toHaveCount(0);
    await expect(status.getByText('Full archive (compressed tar)', { exact: true })).toHaveCount(0);
  } finally {
    completeStatusCheck();
  }
  await expect(status.getByText('Host scheduler (SourceLab stopped)')).toBeVisible();
  await expect(status.getByText('Incremental (restic)', { exact: true })).toBeVisible();
  await expect(status.getByText('A host scheduler must be configured.', { exact: false })).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(390);
});

test('database backup status and monthly settings are separate from additional backups', async ({ page }) => {
  let archivePresence = 'matches_record';
  let attemptActivity: string | undefined;
  const entries = [
    { key: 'backups.enabled', section: 'backups', label: 'Enable additional scheduled backups', type: 'boolean', value: false },
    { key: 'database_backups.enabled', section: 'database_backups', label: 'Enable automatic database backups', type: 'boolean', value: true },
    { key: 'database_backups.frequency', section: 'database_backups', label: 'Backup frequency', type: 'string', value: 'daily', choices: ['daily', 'weekly', 'monthly'] },
    { key: 'database_backups.month_day', section: 'database_backups', label: 'Monthly backup day (UTC)', type: 'integer', value: 1 },
  ].map((item) => ({
    description: item.label, source: 'toml', editable: true, sensitive: false, restart_required: false, restart_pending: false, ...item,
  }));
  await page.route('**/api/v1/auth/me', (route) => route.fulfill({ json: { user } }));
  await page.route('**/api/v1/instance', (route) => route.fulfill({
    json: { name: 'SourceLab', allow_public_registration: false, default_repository_visibility: 'private' },
  }));
  await page.route('**/api/v1/admin/configuration', (route) => {
    if (route.request().method() === 'PATCH') {
      const changes = { 'database_backups.frequency': 'monthly', 'database_backups.month_day': 31 };
      expect(route.request().postDataJSON()).toEqual({ revision: 'initial', changes });
      return route.fulfill({ json: { revision: 'saved', settings: entries.map((entry) => ({
        ...entry, value: (changes as Record<string, string | number>)[entry.key] ?? entry.value,
      })) } });
    }
    return route.fulfill({ json: { revision: 'initial', settings: entries } });
  });
  await page.route('**/api/v1/admin/backups', (route) => route.fulfill({ json: {
    enabled: false, scope: 'full', mode: 'full', runner: 'offline_host', result: 'never',
  } }));
  await page.route('**/api/v1/admin/backups/database', (route) => route.fulfill({ json: {
    enabled: true, scope: 'database', mode: 'full', runner: 'online', result: attemptActivity ? 'running' : 'verified',
    attempt_activity: attemptActivity,
    archive: 'sourcelab-sql-database-20261208T020000Z.tar.gz', archive_presence: archivePresence,
  } }));
  await page.goto('/admin/settings?section=backups');
  await expect(page.getByRole('region', { name: 'Backup status', exact: true }).getByText('Disabled', { exact: true })).toBeVisible();
  await page.getByRole('button', { name: 'Database Backups' }).click();
  const status = page.getByRole('region', { name: 'Database backup status' });
  await expect(status.getByText('Enabled', { exact: true })).toBeVisible();
  await expect(status.getByText('sourcelab-sql-database-20261208T020000Z.tar.gz')).toBeVisible();
  await expect(status.getByText('File metadata matches', { exact: false })).toBeVisible();
  archivePresence = 'missing';
  await status.getByRole('button', { name: 'Refresh status' }).click();
  await expect(status.getByText('Not found at the configured destination', { exact: false })).toBeVisible();
  await expect(status.getByText('sourcelab-sql-database-20261208T020000Z.tar.gz')).toBeVisible();
  const refresh = status.getByRole('button', { name: 'Refresh status' });
  archivePresence = 'not_checked';
  await refresh.click();
  await expect(status.getByText('No matching verification record for the configured destination.', { exact: true })).toBeVisible();
  await expect(status.getByText('File metadata matches', { exact: false })).toHaveCount(0);
  await expect(status.getByText('Not found at the configured destination', { exact: false })).toHaveCount(0);
  await expect(status.getByText('sourcelab-sql-database-20261208T020000Z.tar.gz')).toBeVisible();
  attemptActivity = 'lock_held';
  await refresh.click();
  await expect(status.getByText('Backup runner holds the lock')).toBeVisible();
  attemptActivity = 'no_runner';
  await refresh.click();
  await expect(status.getByText('Attempt ended without a recorded outcome')).toBeVisible();
  await expect(status.getByText('sourcelab-sql-database-20261208T020000Z.tar.gz')).toBeVisible();
  attemptActivity = 'unknown';
  await refresh.click();
  await expect(status.getByText('No completion recorded', { exact: true })).toBeVisible();
  attemptActivity = undefined;
  await refresh.click();
  await expect(status.getByText('Last backup verified', { exact: true })).toBeVisible();
  await expect(page.getByLabel('Backup frequency')).toHaveValue('daily');
  await expect(page.getByLabel('Monthly backup day (UTC)')).toHaveCount(0);
  await page.getByLabel('Backup frequency').selectOption('monthly');
  await page.getByLabel('Monthly backup day (UTC)').fill('31');
  await page.getByRole('button', { name: 'Save changes' }).click();
  await expect(page.getByLabel('Monthly backup day (UTC)')).toHaveValue('31');
});

for (const [section, suffix, region] of [
  ['backups', '', 'Backup status'],
  ['database_backups', '/database', 'Database backup status'],
] as const) {
  test(`production surface recovers a stalled ${section} status read without retrying automatically`, async ({ page }) => {
    await page.clock.install();
    await page.route('**/api/v1/auth/me', (route) => route.fulfill({ json: { user } }));
    await page.route('**/api/v1/instance', (route) => route.fulfill({
      json: { name: 'SourceLab', allow_public_registration: false, default_repository_visibility: 'private' },
    }));
    await page.route('**/api/v1/admin/configuration', (route) => route.fulfill({
      json: { revision: 'initial', settings: [{ key: `${section}.enabled`, section, label: 'Enable backups',
        description: 'Enable backups', type: 'boolean', value: true, source: 'toml',
        editable: true, sensitive: false, restart_required: false, restart_pending: false }] },
    }));
    let reads = 0;
    const endpoint = `/api/v1/admin/backups${suffix}`;
    await page.route(`**${endpoint}`, (route) => {
      reads += 1;
      if (reads === 1) return; // The original GET never sends a response.
      if (reads === 3) return route.fulfill({ status: 403 });
      return route.fulfill({ json: { enabled: true, scope: 'database', mode: 'full', runner: 'online',
        result: 'verified', archive: 'recovered-backup.tar.gz' } });
    });
    const requested = page.waitForRequest((req) => new URL(req.url()).pathname === endpoint);
    await page.goto(`/admin/settings?section=${section}`);
    await requested;
    const status = page.getByRole('region', { name: region, exact: true });
    const refresh = status.getByRole('button', { name: 'Refresh status' });
    await expect(refresh).toBeDisabled();
    await page.clock.fastForward(10_001);
    await expect(status).toHaveAttribute('aria-busy', 'false');
    await expect(status.getByRole('status')).toContainText('timed out');
    await expect(refresh).toBeEnabled();
    await page.clock.fastForward(30_000);
    expect(reads).toBe(1);
    await refresh.click();
    await expect(status.getByText('recovered-backup.tar.gz')).toBeVisible();
    await refresh.click();
    await expect(status.getByRole('status')).toContainText('couldn’t check backup status');
    await expect(status.getByText('recovered-backup.tar.gz')).toHaveCount(0);
    expect(reads).toBe(3);
  });
}
