import { expect, test } from './fixture';
import type { Mirror } from '../../src/lib/api/repository-mirrors';

const repoId = '00000000-0000-4000-8000-000000000051';
const userId = '00000000-0000-4000-8000-000000000052';
const reviewId = '00000000-0000-4000-8000-000000000053';
const replacementId = '00000000-0000-4000-8000-000000000055';
const localBranch = 'a'.repeat(32);
const repo = {
  id: repoId, project_id: '00000000-0000-4000-8000-000000000054', owner: 'river',
  slug: 'renderer', description: 'Mirror fixture', visibility: 'private',
  archived: false, issues_enabled: true, pulls_enabled: true, provisioning_state: 'active',
  lore_remote_name: 'river/renderer', lore_remote_url: null, created_at: '2026-12-01T00:00:00Z',
};
const catalog = {
  branches: [{ id: localBranch, name: 'main', category: '', revision: 'a'.repeat(64), current: true }],
  default_id: localBranch, can_publish: true,
};

for (const [width, colorScheme] of [[390, 'dark'], [1440, 'light']] as const) {
  test(`production surface configures and reviews mirrors at ${width}px in ${colorScheme}`, async ({
    page, context, baseURL,
  }) => {
    if (!baseURL) throw Error('Preview URL is required');
    await page.setViewportSize({ width, height: 844 });
    await page.emulateMedia({ colorScheme });
    await context.addCookies([{ name: 'sourcelab_csrf', value: 'mirror-fixture', url: baseURL }]);
    await page.route('**/api/v1/auth/me', (route) =>
      route.fulfill({ json: { user: { id: userId, username: 'river', email: 'river@example.test' } } }));
    await page.route('**/api/v1/repos/by-path/river/renderer', (route) =>
      route.fulfill({ json: repo }));
    await page.route(`**/api/v1/repos/${repoId}/settings*`, (route) =>
      route.fulfill({
        json: {
          repository: repo, owner: { id: userId, username: 'river' }, collaborators: [],
          storage: { storage_bytes: 0, revision_count: 0, latest_revision: '', stats_available: false },
          default_branch_supported: false,
        },
      }));
    await page.route(`**/api/v1/repos/${repoId}/permissions`, (route) =>
      route.fulfill({ json: { can_view: true, can_write: true, can_admin: true, can_create_issue: true, archived: false, issues_enabled: true, pulls_enabled: true } }));
    await page.route('**/api/v1/instance', (route) =>
      route.fulfill({ json: { name: 'SourceLab', allow_public_registration: true, default_repository_visibility: 'private' } }));
    await page.route(`**/api/v1/repos/${repoId}/open-counts`, (route) =>
      route.fulfill({ json: { open_issues: 0, open_pull_requests: 0 } }));
    await page.route(`**/api/v1/repos/${repoId}/branch-catalog*`, (route) =>
      route.fulfill({ json: catalog }));
    await page.route('**/api/v1/user/work/recent', (route) => route.fulfill({ status: 204 }));

    const firstScheduleEdit = Promise.withResolvers<void>();
    let scheduleEdits = 0;
    let mappingCreations = 0;
    let destinationConfigured = false;
    let replayDirection: 'push' | 'pull' | null = null;
    let mirrored: Mirror | undefined;
    let statusOverride: string | undefined;
    let paused: false | 'team' | 'instance' = false;
    let repositoryPaused = false;
    await page.route(`**/api/v1/repos/${repoId}/mirrors**`, async (route) => {
      const request = route.request();
      if (request.method() === 'GET') {
        await route.fulfill({ json: {
          available: !paused && !repositoryPaused,
          instance_paused: paused === 'instance',
          team_paused: paused === 'team',
          repository_paused: repositoryPaused,
          can_change_policy: true,
          can_manage_peers: Boolean(paused),
          commit_replay_allowed: true,
          peers: destinationConfigured ? [{ id: 'staging', label: 'Staging', kind: 'git', branch: 'release' }] : [],
          mirrors: mirrored ? [{ ...mirrored, status: statusOverride ?? mirrored.status }] : [],
        } });
        return;
      }
      expect(request.headers()['x-csrf-token']).toBe('mirror-fixture');
      if (request.method() === 'PUT' && request.url().endsWith('/policy')) {
        const body = request.postDataJSON();
        expect(['paused', 'inherit']).toContain(body.policy);
        repositoryPaused = body.policy === 'paused';
        await route.fulfill({ status: 204 });
        return;
      }
      if (request.method() === 'DELETE') {
        mirrored = undefined;
      } else if (request.url().endsWith('/run')) {
        if (mirrored) mirrored = {
          ...mirrored, status: 'awaiting_resolution',
          review_id: mirrored.status === 'review_closed' ? replacementId : reviewId,
        };
      } else if (request.method() === 'PATCH' && paused) {
        expect(request.postDataJSON()).toEqual({ enabled: false });
        if (mirrored) mirrored = { ...mirrored, enabled: false };
      } else if (request.method() === 'PATCH') {
        const direction = replayDirection ?? 'two_way';
        const interval_minutes = replayDirection ? 60 : 45;
        expect(request.postDataJSON()).toEqual({ direction, overwrite: false, replay: Boolean(replayDirection), interval_minutes, enabled: true });
        if (direction === 'two_way' && ++scheduleEdits === 1) {
          await firstScheduleEdit.promise;
          await route.fulfill({ status: 409, json: { error: 'Mirror is busy. Try again.' } });
          return;
        }
        if (mirrored) mirrored = { ...mirrored, direction, replay: Boolean(replayDirection), interval_minutes };
      } else {
        expect(request.postDataJSON()).toEqual({
          local_branch: localBranch, peer_ref: 'staging', direction: 'pull', overwrite: false, replay: false,
          interval_minutes: 60, enabled: true,
        });
        if (++mappingCreations === 1) {
          await route.fulfill({ status: 409, json: { error: 'Mapping could not be created. Try again.' } });
          return;
        }
        mirrored = {
          id: 'job-1', local_branch: localBranch, peer_ref: 'staging', peer_branch: 'release',
          direction: 'pull', overwrite: false, replay: false, interval_minutes: 60, enabled: true, running: false,
          status: 'pending', last_run: 0, next_due: 1796688000,
        };
      }
      await route.fulfill({ status: 204 });
    });

    await page.goto('/river/renderer/settings/mirrors');
    await expect(page.getByText('No configured mirror destinations are available', { exact: false })).toBeVisible();
    await expect(page.getByRole('button', { name: 'Add branch mapping' })).toHaveCount(0);
    destinationConfigured = true;
    await page.getByRole('button', { name: 'Refresh status' }).click();
    await page.getByRole('button', { name: 'Add branch mapping' }).click();
    const addDialog = page.getByRole('dialog', { name: 'Add branch mapping' });
    await expect(addDialog.getByLabel('Local Lore branch')).toBeFocused();
    await page.getByLabel('Local Lore branch').selectOption(localBranch);
    await page.getByLabel('Destination', { exact: true }).selectOption('staging');
    await expect(page.getByRole('checkbox', { name: 'Overwrite destination changes' })).not.toBeChecked();
    await expect(page.getByText('This mirror never writes back to the remote.', { exact: false })).toBeVisible();
    const create = addDialog.getByRole('button', { name: 'Create mapping' });
    await create.press('Enter');
    await expect(addDialog.getByRole('alert')).toHaveText('Mapping could not be created. Try again.');
    await expect(addDialog.getByLabel('Local Lore branch')).toBeFocused();
    await expect(addDialog.getByLabel('Local Lore branch')).toHaveValue(localBranch);
    await expect(addDialog.getByLabel('Destination', { exact: true })).toHaveValue('staging');
    await create.press('Enter');
    await expect(addDialog).toBeHidden();
    expect(mappingCreations).toBe(2);
    await expect(page.getByRole('button', { name: 'Refresh status' })).toBeFocused();
    await expect(page.getByText('Waiting for first sync')).toBeVisible();
    for (const [status, message] of [
      ['local_publish_candidate_failed', 'Could not prepare a verified Lore commit. No branch update was attempted.'],
      ['local_publish_candidate_pin_failed', 'The temporary Lore checkout did not match the expected branch revision. No branch update was attempted.'],
      ['local_publish_candidate_stage_failed', 'Could not prepare and stage the snapshot in the temporary Lore checkout. No branch update was attempted.'],
      ['local_publish_candidate_commit_failed', 'Lore did not create the expected local mirror commit. No branch update was attempted.'],
      ['local_publish_candidate_verify_failed', 'The prepared Lore commit could not be verified against the source snapshot. No branch update was attempted.'],
      ['local_publish_push_unconfirmed', 'Lore did not confirm the push. Check branch protection and the mirror owner’s write access.'],
      ['local_publish_unverified', 'Could not verify the new Lore revision. Check the branch tip before retrying.'],
    ] as const) {
      statusOverride = status;
      await page.getByRole('button', { name: 'Refresh status' }).click();
      await expect(page.getByText(message, { exact: true })).toBeVisible();
    }

    statusOverride = undefined;
    const edit = page.getByRole('button', { name: 'Edit', exact: true });
    const editor = page.getByRole('dialog', { name: 'Edit mirror' });
    const interval = editor.getByLabel('Sync interval (minutes)');
    for (const dismiss of ['escape', 'backdrop', 'cancel']) {
      await edit.click();
      await expect(editor.getByLabel('Direction')).toBeFocused();
      await expect(editor).toContainText('Local Lore: main · Remote: release');
      expect(await editor.evaluate((node) => node.matches(':modal') && node.scrollWidth <= node.clientWidth)).toBe(true);
      await expect(interval).toHaveValue('60');
      await interval.fill('10');
      if (dismiss === 'escape') await page.keyboard.press('Escape');
      else if (dismiss === 'backdrop') await page.mouse.click(4, 4);
      else await editor.getByRole('button', { name: 'Cancel' }).click();
      await expect(editor).toBeHidden();
      await expect(edit).toBeFocused();
    }

    await edit.click();
    await expect(page.getByRole('checkbox', { name: 'Replay commits', exact: false })).not.toBeChecked();
    await page.getByLabel('Direction').selectOption('push');
    await page.getByRole('checkbox', { name: 'Overwrite destination changes' }).check();
    await page.getByRole('checkbox', { name: 'Replay commits', exact: false }).check();
    await expect(page.getByRole('checkbox', { name: 'Overwrite destination changes' })).not.toBeChecked();
    await expect(page.getByRole('checkbox', { name: 'Overwrite destination changes' })).toBeDisabled();
    replayDirection = 'push';
    await page.getByRole('button', { name: 'Save mirror', exact: true }).click();
    await expect(page.getByText('Experimental replay', { exact: false })).toBeVisible();
    await page.getByRole('button', { name: 'Edit', exact: true }).click();
    await page.getByLabel('Direction').selectOption('pull');
    await expect(page.getByRole('checkbox', { name: 'Replay commits', exact: false })).not.toBeChecked();
    await page.getByRole('checkbox', { name: 'Replay commits', exact: false }).check();
    await expect(page.getByText('Git changes and titles to Lore', { exact: false })).toBeVisible();
    replayDirection = 'pull';
    await page.getByRole('button', { name: 'Save mirror', exact: true }).click();
    await expect(page.getByText('Experimental replay', { exact: false })).toBeVisible();
    replayDirection = null;
    await page.getByRole('button', { name: 'Edit', exact: true }).click();
    await page.getByLabel('Direction').selectOption('two_way');
    await expect(page.getByRole('checkbox', { name: 'Replay commits', exact: false })).toHaveCount(0);
    await expect(page.getByRole('checkbox', { name: 'Overwrite destination changes' })).toHaveCount(0);
    const save = editor.getByRole('button', { name: 'Save mirror', exact: true });
    await interval.fill('0');
    await save.click();
    await expect(interval).toBeFocused();
    expect(scheduleEdits).toBe(0);
    await interval.fill('45');
    await save.press('Enter');
    try {
      await expect(editor.getByRole('button', { name: 'Saving…' })).toBeDisabled();
      await expect(editor.getByRole('button', { name: 'Cancel' })).toBeDisabled();
      await page.keyboard.press('Escape');
      await page.mouse.click(4, 4);
      await expect(editor).toBeVisible();
    } finally {
      firstScheduleEdit.resolve();
    }
    await expect(editor.getByRole('alert')).toHaveText('Mirror is busy. Try again.');
    await expect(editor.getByLabel('Direction')).toBeFocused();
    await expect(interval).toHaveValue('45');
    await save.press('Enter');
    await expect(editor).toBeHidden();
    await expect(edit).toBeFocused();
    expect(scheduleEdits).toBe(2);
    await expect(page.getByText('Every 45 min', { exact: false })).toBeVisible();
    await page.getByRole('button', { name: 'Sync now' }).click();
    await expect(page.getByText('Paused: branches diverged')).toBeVisible();
    await expect(page.getByText('Both branches changed since the last sync.', { exact: false })).toBeVisible();
    await expect(page.getByRole('link', { name: 'Review sync pull request' })).toHaveAttribute('href', `/dashboard/pulls/${reviewId}`);
    await page.getByRole('button', { name: 'Edit', exact: true }).click();
    await expect(page.getByLabel('Direction')).toBeDisabled();
    await expect(page.getByRole('checkbox', { name: 'Enable scheduled sync' })).toBeEnabled();
    await page.getByRole('button', { name: 'Cancel', exact: true }).click();
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);

    if (mirrored) mirrored = { ...mirrored, status: 'review_closed', review_id: null, review_pending: true };
    await page.getByRole('button', { name: 'Refresh status' }).click();
    await expect(page.getByText('Paused: sync review closed')).toBeVisible();
    await expect(page.getByText('The sync review was closed without merging.', { exact: false })).toBeVisible();
    await expect(page.getByRole('link', { name: 'Review sync pull request' })).toHaveCount(0);
    await page.getByRole('button', { name: 'Edit', exact: true }).click();
    await expect(page.getByLabel('Direction')).toBeDisabled();
    await page.getByRole('button', { name: 'Cancel', exact: true }).click();
    await page.getByRole('button', { name: 'Sync now' }).click();
    await expect(page.getByRole('link', { name: 'Review sync pull request' })).toHaveAttribute('href', `/dashboard/pulls/${replacementId}`);

    if (mirrored) mirrored = { ...mirrored, status: 'reviewed_peer_moved' };
    await page.getByRole('button', { name: 'Refresh status' }).click();
    await expect(page.getByText('A branch changed after the merge.', { exact: false })).toBeVisible();
    await expect(page.getByRole('link', { name: 'Review sync pull request' })).toHaveCount(0);

    if (mirrored) mirrored = { ...mirrored, status: 'review_disabled' };
    await page.getByRole('button', { name: 'Refresh status' }).click();
    await expect(page.getByText('Enable pull requests so SourceLab can review the changed branches.', { exact: false })).toBeVisible();
    await expect(page.getByRole('link', { name: 'Review sync pull request' })).toHaveCount(0);

    if (mirrored) mirrored = { ...mirrored, direction: 'pull', review_id: null, status: 'reviewed' };
    await page.getByRole('button', { name: 'Refresh status' }).click();
    await expect(page.getByText('Reviewed · local differences kept')).toBeVisible();
    await expect(page.getByRole('link', { name: 'Review sync pull request' })).toHaveCount(0);
    const policy = page.getByRole('region', { name: 'Managed mirroring policy', exact: true });
    const choice = policy.getByRole('combobox', { name: 'Repository mirroring policy' });
    const savePolicy = policy.getByRole('button', { name: 'Save mirroring policy' });
    await expect(choice).toHaveValue('inherit');
    await expect(savePolicy).toBeDisabled();
    await choice.selectOption('paused');
    await expect(policy.getByText('Unsaved mirroring policy.')).toBeVisible();
    await savePolicy.click();
    await expect(policy.getByText('Effective policy: Paused by repository policy.')).toBeVisible();
    await expect(page.getByRole('button', { name: 'Sync now' })).toHaveCount(0);
    await expect(page.getByRole('button', { name: 'Disable schedule' })).toBeVisible();
    paused = 'team';
    await page.getByRole('button', { name: 'Refresh status' }).click();
    await expect(page.getByText('Paused by Team policy', { exact: true })).toBeVisible();
    await expect(page.getByText(/The owning Team paused managed mirroring/)).toBeVisible();
    await choice.selectOption('inherit');
    await savePolicy.click();
    await expect(savePolicy).toBeDisabled();
    await expect(policy.getByText('Effective policy: Paused by Team policy.')).toBeVisible();
    await expect(choice).toHaveValue('inherit');
    expect(mirrored?.enabled).toBe(true);
    await expect(page.getByRole('button', { name: 'Sync now' })).toHaveCount(0);
    await expect(page.getByRole('button', { name: 'Disable schedule' })).toBeVisible();
    paused = 'instance';
    await page.getByRole('button', { name: 'Refresh status' }).click();
    await expect(page.getByText('Paused by instance policy', { exact: true })).toBeVisible();
    await expect(page.getByText(/paused managed mirroring\. No new transfers/)).toBeVisible();
    await expect(page.getByRole('button', { name: 'Add mirror destination' })).toHaveCount(0);
    await expect(page.getByRole('button', { name: 'Sync now' })).toHaveCount(0);
    await page.getByRole('button', { name: 'Disable schedule' }).click();
    await expect(page.getByText('Mirror disabled.')).toBeVisible();
    await page.getByRole('button', { name: 'Remove', exact: true }).click();
    await page.getByRole('button', { name: 'Confirm removal' }).click();
    await expect(page.getByText('No mirrors configured yet.')).toBeVisible();
  });
}
