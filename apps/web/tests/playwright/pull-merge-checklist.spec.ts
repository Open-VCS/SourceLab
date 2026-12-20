import { expect, test } from './fixture';

const repo = '00000000-0000-4000-8000-000000000060';
const pull = '00000000-0000-4000-8000-000000000064';
const user = '00000000-0000-4000-8000-000000000062';
const stamp = '2026-12-08T13:00:00Z';
const base = 'a'.repeat(64);
const head = 'b'.repeat(64);

for (const [width, colorScheme] of [[320, 'light'], [390, 'dark'], [1440, 'light']] as const) {
  test(`production surface lists independent merge checklist results at ${width}px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    await page.emulateMedia({ colorScheme });
    await page.route('**/api/v1/auth/me', (route) => route.fulfill({ json: { user: {
      id: user, username: 'fern', email: 'fern@example.test',
    } } }));
    await page.route('**/api/v1/instance', (route) => route.fulfill({ json: {
      name: 'SourceLab', default_repository_visibility: 'private', allow_public_registration: true,
    } }));
    await page.route('**/api/v1/user/work/items?*', (route) => route.fulfill({ json: { items: [], counts: {}, next_offset: null } }));
    await page.route('**/api/v1/user/work/todos?*', (route) => route.fulfill({ json: { items: [], total: 0, next_offset: null } }));
    await page.route('**/api/v1/user/work/recent', (route) => route.fulfill({ status: 204 }));
    await page.route('**/api/v1/user/work/todos/status?*', (route) => route.fulfill({ json: { saved: false } }));
    const path = `**/api/v1/user/work/pulls/${pull}`;
    await page.route(path, (route) => route.fulfill({ json: {
      id: pull, kind: 'pull', state: 'open', title: 'Verify the merge checklist', description: '',
      repository: 'fern/check', repository_id: repo, repository_href: '/fern/check',
      href: `/dashboard/pulls/${pull}`, occurred_at: stamp, source_branch: 'feature', target_branch: 'main',
      can_manage_people: false, assignees: [], reviewers: [], can_merge: true, base_revision: base, head_revision: head,
    } }));
    await page.route(`${path}/discussion?*`, (route) => route.fulfill({ json: {
      can_comment: true, can_review: false, items: [], next_offset: null, summary: { approved: 0, changes_requested: 1 },
    } }));
    let conflictReads = 0;
    const conflictFile = 'Content/BP_InGameCharacter.uasset';
    const conflicts = `**/api/v1/repos/${repo}/pulls/${pull}/conflicts`;
    const pendingConflict = Promise.withResolvers<void>();
    await page.route(conflicts, async (route) => {
      expect(route.request().method()).toBe('GET');
      const read = ++conflictReads;
      if (read === 2) await pendingConflict.promise;
      const report = read === 1
        ? { state: 'conflicting', count: 1, paths: [conflictFile], detail: 'Resolve the conflict in Lore.' }
        : { state: 'stale', count: 0, paths: [], detail: 'A branch moved.' };
      return route.fulfill({ json: { ...report, base_revision: base, head_revision: head } });
    });
    await page.route(`**/api/v1/repos/${repo}/compare?*`, (route) => route.fulfill({ json: {
      base, head, files_changed: 1, additions: 0, deletions: 0, files: [
        { path: conflictFile, action: 'keep', binary: true, patch: '', additions: 0, deletions: 0 },
      ],
    } }));
    let statusReads = 0;
    const pendingStatuses = Promise.withResolvers<void>();
    await page.route(`**/api/v1/repos/${repo}/revision-statuses?*`, async (route) => {
      expect(route.request().method()).toBe('GET');
      if (++statusReads === 2) await pendingStatuses.promise;
      return route.fulfill({ json: { revision: head, items: [] } });
    });
    let reads = 0;
    let completeRetry!: () => void;
    const retryCanComplete = new Promise<void>((resolve) => { completeRetry = resolve; });
    await page.route(`**/api/v1/repos/${repo}/pulls/${pull}/merge-job`, (route) =>
      route.fulfill({ json: { enabled: false, job: null } }),
    );
    await page.route(`**/api/v1/repos/${repo}/pulls/${pull}/merge`, async (route) => {
      expect(route.request().method()).toBe('GET');
      expect(route.request().headers()['x-sourcelab-merge-checklist']).toBe('1');
      reads++;
      if (reads === 1) return route.fulfill({ status: 503, json: { error: 'Temporary connection error' } });
      if (reads === 2) await retryCanComplete;
      return route.fulfill({ json: {
        state: 'blocked', reason: 'Some merge checks could not be verified.', checks: [
          { key: 'pull_state', status: 'passed', detail: 'The pull request is open.' },
          { key: 'source_revision', status: 'unavailable', detail: 'Lore did not provide a current branch revision.' },
          { key: 'target_revision', status: 'failed', detail: 'The target moved.' },
          { key: 'approvals', status: 'failed', detail: '0 of 2 required independent approvals.' },
          { key: 'change_requests', status: 'failed', detail: 'A participant requested changes.' },
          { key: 'required_revision_checks', ...(reads > 2
            ? { status: 'failed', detail: '1 of 3 required external checks passed. ci/z-test: failed.' }
            : { status: 'pending', detail: '0 of 1 required external checks passed. ci/build: not reported.' }) },
          { key: 'previous_attempt', status: 'pending', detail: 'A recorded attempt requires confirmation.' },
          { key: 'native_conflicts', status: 'not_checked', detail: 'Only checked during native merge preparation.' },
        ],
      } });
    });

    await page.goto(`/dashboard/pulls/${pull}`);
    const checklist = page.getByRole('region', { name: 'Merge readiness checklist' });
    const row = (label: string) => checklist.getByRole('listitem').filter({ hasText: label });
    await expect(page.getByRole('alert')).toContainText('Temporary connection error');
    expect(reads).toBeLessThanOrEqual(2);
    await expect(checklist).toHaveCount(0);
    await expect(page.getByRole('button', { name: 'Check merge status', exact: true })).toHaveCount(0);
    completeRetry();
    const details = page.getByText('Merge check details', { exact: true });
    await expect(details).toBeVisible();
    await expect(row('Target revision')).toBeHidden();
    await details.click();
    await expect(row('Pull request state')).toContainText('Passed');
    await expect(row('Source revision')).toContainText('Unavailable');
    await expect(row('Target revision')).toContainText('Blocked');
    await expect(row('Independent approvals')).toContainText('0 of 2 required independent approvals.');
    await expect(row('Requests for changes')).toContainText('Blocked');
    await expect(row('Required external checks')).toContainText('ci/build: not reported.');
    await expect(row('Required external checks')).toContainText('Pending');
    await expect(row('Previous merge attempt')).toContainText('Pending');
    const refresh = page.getByRole('button', { name: 'Refresh revision statuses' });
    try {
      await refresh.press('Enter');
      await expect.poll(() => statusReads).toBe(2);
      await expect(refresh).toBeFocused();
      await expect(refresh).toHaveAttribute('aria-disabled', 'true');
      await page.keyboard.press('Space');
      await page.keyboard.press('Enter');
    } finally {
      pendingStatuses.resolve();
    }
    await expect.poll(() => reads).toBe(3);
    await expect(refresh).toBeFocused();
    expect(statusReads).toBe(2);
    await expect(details).toBeVisible();
    if (!(await row('Required external checks').isVisible())) await details.click();
    await expect(row('Required external checks')).toContainText('ci/z-test: failed.');
    await expect(row('Required external checks')).toContainText('Blocked');
    await expect(page.getByRole('button', { name: 'Merge pull request', exact: true })).toHaveCount(0);
    await expect(row('File conflicts')).toHaveCount(0);
    const conflict = page.getByRole('region', { name: 'Lore merge conflicts' });
    await expect(conflict.getByText('1 conflicted file')).toBeVisible();
    await expect(conflict.getByRole('list', { name: 'Conflicted files' })).toContainText(conflictFile);
    await page.getByRole('button', { name: 'Changes', exact: true }).click();
    await expect(conflict.getByText('1 conflicted file')).toBeVisible();
    expect(conflictReads).toBe(1);
    const recheck = conflict.getByRole('button', { name: 'Recheck conflicts' });
    const conversation = page.getByRole('button', { name: 'Conversation', exact: true });
    try {
      await recheck.press('Enter');
      await expect.poll(() => conflictReads).toBe(2);
      await expect(recheck).toBeFocused();
      await expect(recheck).toHaveAttribute('aria-disabled', 'true');
      await page.keyboard.press('Space');
      await page.keyboard.press('Tab');
      await expect(conversation).toBeFocused();
    } finally {
      pendingConflict.resolve();
    }
    await expect(conflict.getByText('Conflict check is out of date')).toBeVisible();
    await expect(conversation).toBeFocused();
    expect(conflictReads).toBe(2);
    await expect(conflict.getByText(conflictFile)).toHaveCount(0);
    await expect(page.getByRole('button', { name: 'Merge pull request', exact: true })).toHaveCount(0);
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
  });
}
