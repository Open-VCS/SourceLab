import { expect, test } from './fixture';

const repoId = '00000000-0000-4000-8000-000000000040';
const userId = '00000000-0000-4000-8000-000000000042';
const path = '/river/renderer';
const repo = {
  id: repoId,
  project_id: '00000000-0000-4000-8000-000000000041',
  owner: 'river',
  slug: 'renderer',
  description: 'Dialog fixture',
  visibility: 'private',
  archived: false,
  issues_enabled: true,
  pulls_enabled: true,
  provisioning_state: 'active',
  lore_remote_name: 'river/renderer',
  lore_remote_url: null,
  created_at: '2026-12-01T00:00:00Z',
};

for (const [width, colorScheme] of [
  [390, 'dark'],
  [1440, 'light'],
] as const) {
  test(`production surface keeps focus in repository confirmations at ${width}px`, async ({
    page,
  }) => {
    await page.setViewportSize({ width, height: 850 });
    await page.emulateMedia({ colorScheme });
    await page.route('**/api/v1/auth/me', (route) =>
      route.fulfill({
        json: {
          user: { id: userId, username: 'river', email: 'river@example.test' },
        },
      }),
    );
    let readOnly = false;
    await page.route('**/api/v1/instance', (route) =>
      route.fulfill({
        json: {
          name: 'SourceLab',
          allow_public_registration: true,
          default_repository_visibility: 'private',
          read_only: readOnly,
        },
      }),
    );
    await page.route(`**/api/v1/repos/by-path${path}`, (route) =>
      route.fulfill({ json: repo }),
    );
    await page.route(`**/api/v1/repos/${repoId}/permissions`, (route) =>
      route.fulfill({
        json: {
          can_view: true,
          can_write: true,
          can_admin: true,
          can_create_issue: true,
          archived: false,
          issues_enabled: true,
          pulls_enabled: true,
        },
      }),
    );
    let deletionAllowed: boolean | undefined;
    await page.route(`**/api/v1/repos/${repoId}/settings*`, (route) =>
      route.fulfill({
        json: {
          repository: repo,
          owner: { id: userId, username: 'river' },
          collaborators: [],
          storage: {
            storage_bytes: 0,
            revision_count: 0,
            latest_revision: '',
            stats_available: false,
          },
          default_branch_supported: false,
          managed_deletion_allowed: deletionAllowed,
        },
      }),
    );
    let mutations = 0;
    await page.route(`**/api/v1/repos/${repoId}**`, (route) => {
      if (route.request().method() === 'GET') return route.fallback();
      mutations++;
      return route.fulfill({ status: 500 });
    });

    await page.goto(`${path}/settings/repository`);
    const opener = page.getByRole('button', {
      name: 'Delete repository',
      exact: true,
    });
    const dialog = page.getByRole('dialog', { name: 'Delete renderer?' });
    const cancel = dialog.getByRole('button', { name: 'Cancel', exact: true });
    const confirm = dialog.getByRole('button', { name: 'Permanently delete' });
    const input = dialog.getByLabel('Repository name');
    await opener.focus();
    await page.keyboard.press('Enter');
    await expect(dialog).toBeVisible();
    await expect(cancel).toBeFocused();
    expect(
      await dialog.evaluate((element) => element.matches(':modal')),
    ).toBeTruthy();
    await expect(dialog).toHaveAccessibleDescription(/permanently deletes/i);
    await expect(confirm).toBeDisabled();
    await input.fill('Renderer');
    await expect(confirm).toBeDisabled();
    await input.fill('renderer');
    await expect(confirm).toBeEnabled();

    for (let press = 0; press < 6; press++) {
      await page.keyboard.press('Tab');
      const escaped = await dialog.evaluate((element) => {
        const focus = document.activeElement;
        return focus !== document.body && !element.contains(focus);
      });
      expect(escaped).toBe(false);
    }
    expect(
      await page.evaluate(() => document.documentElement.scrollWidth),
    ).toBe(width);
    await page.keyboard.press('Escape');
    await expect(dialog).toBeHidden();
    await expect(opener).toBeFocused();
    await page.keyboard.press('Enter');
    await expect(input).toHaveValue('');
    await page.mouse.click(4, 4);
    await expect(dialog).toBeHidden();
    await expect(opener).toBeFocused();

    for (const [trigger, heading] of [
      ['Archive', 'Archive repository?'],
      ['Transfer', 'Transfer ownership'],
    ]) {
      const button = page.getByRole('button', { name: trigger, exact: true });
      await button.click();
      const other = page.getByRole('dialog', { name: heading });
      await expect(
        other.getByRole('button', { name: 'Cancel', exact: true }),
      ).toBeFocused();
      await page.keyboard.press('Escape');
      await expect(other).toBeHidden();
      await expect(button).toBeFocused();
    }
    deletionAllowed = false;
    await page.reload();
    await expect(opener).toBeDisabled();
    await expect(page.getByText('Instance policy pauses repository deletion through SourceLab.', { exact: false })).toBeVisible();
    await expect(page.getByRole('button', { name: 'Archive', exact: true })).toBeEnabled();
    await expect(dialog).toBeHidden();
    await expect(page.getByRole('combobox', { name: 'Visibility', exact: true })).toBeEnabled();
    await expect(page.getByRole('checkbox', { name: 'Issues enabled' })).toBeEnabled();

    readOnly = true;
    await page.reload();
    const settingsReason = page.getByRole('status').filter({ hasText: 'Repository visibility and features cannot be changed.' });
    const lifecycleReason = page.getByRole('status').filter({ hasText: 'Repositories cannot be archived, transferred, or deleted.' });
    await expect(settingsReason).toBeVisible();
    await expect(lifecycleReason).toBeVisible();
    const visibility = page.getByRole('combobox', { name: 'Visibility', exact: true });
    await expect(visibility).toBeDisabled();
    await expect(visibility).toHaveAccessibleDescription(/read-only/);
    await expect(page.getByRole('checkbox', { name: 'Issues enabled' })).toBeDisabled();
    await expect(page.getByRole('button', { name: 'Save visibility and features' })).toBeDisabled();
    await expect(page.getByRole('button', { name: 'Archive', exact: true })).toBeDisabled();
    await expect(page.getByRole('button', { name: 'Transfer', exact: true })).toBeDisabled();
    await expect(opener).toBeDisabled();
    await expect(page.getByText('Only instance administrators can make repositories public on this instance.')).toHaveCount(0);
    await expect(page.getByText('You can still archive this repository.', { exact: false })).toHaveCount(0);
    await expect(dialog).toBeHidden();
    expect(mutations).toBe(0);
  });
}
