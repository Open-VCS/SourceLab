import { expect, type Page, test } from './fixture';
import { themeToken } from './theme-token';

const pullId = '00000000-0000-4000-8000-000000000064';
const userId = '00000000-0000-4000-8000-000000000062';
const repositoryId = '00000000-0000-4000-8000-000000000060';
const source =
  'fa11111111111111111111111111111111111111111111111111111111111111';
const target =
  'fb22222222222222222222222222222222222222222222222222222222222222';
const revision =
  'fc33333333333333333333333333333333333333333333333333333333333333';
const reviewId = '00000000-0000-4000-8000-000000000065';
const location = `/dashboard/pulls/${pullId}`;
const detailURL = `**/api/v1/user/work/pulls/${pullId}`;
const sourceBranchId = 'a'.repeat(32);
const mergeURL = `**/api/v1/repos/${repositoryId}/pulls/${pullId}/merge`;
const mergeJobURL = `${mergeURL}-job`;
const timestamp = '2026-12-07T13:00:00Z';
const details = {
  id: pullId,
  kind: 'pull',
  state: 'open',
  title: 'Merge the Lore documentation',
  description: 'This is a **test** pull request.',
  repository: 'river/sourcelab',
  repository_id: repositoryId,
  repository_href: '/river/sourcelab',
  href: location,
  occurred_at: timestamp,
  source_branch: 'review-documentation',
  target_branch: 'main',
  base_revision: target,
  head_revision: source,
  can_manage_people: false,
  can_change_state: true,
  can_merge: true,
  assignees: [],
  reviewers: [],
};

async function workspace(page: Page, authorized = true, canDelete = false) {
  await page.route(mergeJobURL, (route) =>
    route.fulfill({ json: { enabled: false, job: null } }),
  );
  let isDraft = false;
  let merged = false;
  let detailLoads = 0;
  let head = source;
  const branchDeletion = canDelete ? { can_delete_source_branch: true, source_branch_id: sourceBranchId } : {};
  await page.route('**/api/v1/auth/me', (route) =>
    route.fulfill({
      json: {
        user: {
          id: userId,
          username: 'fern',
          email: 'fern@source.example.test',
        },
      },
    }),
  );
  await page.route('**/api/v1/instance', (route) =>
    route.fulfill({
      json: {
        name: 'SourceLab',
        default_repository_visibility: 'private',
        allow_public_registration: true,
      },
    }),
  );
  await page.route('**/api/v1/user/work/items?*', (route) =>
    route.fulfill({
      json: {
        items: [],
        counts: {},
        next_offset: null,
      },
    }),
  );
  await page.route('**/api/v1/user/work/todos?*', (route) =>
    route.fulfill({
      json: {
        items: [],
        total: 0,
        next_offset: null,
      },
    }),
  );
  await page.route('**/api/v1/user/work/recent', (route) =>
    route.fulfill({ json: { recorded: true } }),
  );
  await page.route(detailURL, (route) => {
    detailLoads++;
    return route.fulfill({
      json: merged
        ? {
            ...details,
            ...branchDeletion,
            state: 'merged',
            can_merge: false,
            can_change_state: false,
            merged_revision: revision,
          }
        : { ...details, ...branchDeletion, draft: isDraft, head_revision: head, can_merge: authorized, can_change_draft: authorized },
    });
  });
  await page.route(
    `**/api/v1/user/work/pulls/${pullId}/discussion**`,
    (route) =>
      route.fulfill({
        json: {
          items: [],
          can_comment: true,
          can_review: !merged,
          next_offset: null,
          summary: { approved: head === source ? 1 : 0, changes_requested: 0 },
        },
      }),
  );
  await page.route(`**/api/v1/user/work/pulls/${pullId}/review-threads?*`, (route) =>
    route.fulfill({ json: { items: [], can_comment: true, next_offset: null } }),
  );
  await page.route(`**/api/v1/user/work/pulls/${pullId}/draft`, (route) => {
    expect(route.request().method()).toBe('PATCH');
    expect(route.request().headers()['x-csrf-token']).toBe('fixture-csrf');
    isDraft = route.request().postDataJSON().draft;
    return route.fulfill({ status: 204 });
  });
  return {
    confirm: () => {
      merged = true;
    },
    detailLoads: () => detailLoads,
    repin: () => { head = revision; },
    draft: () => isDraft,
    createDraft: () => { isDraft = true; },
  };
}

test('production surface checks and confirms a pinned merge, refreshes detail, and preserves the Markdown draft', async ({
  page,
  context,
  baseURL,
}) => {
  if (!baseURL) throw new Error('Preview URL required');
  await page.setViewportSize({ width: 390, height: 900 });
  await context.addCookies([
    { name: 'sourcelab_csrf', value: 'fixture-csrf', url: baseURL },
  ]);
  const runtime = await workspace(page);
  let checks = 0;
  let writes = 0;
  let releaseSource = () => {};
  const pendingSource = new Promise<void>((resolve) => { releaseSource = resolve; });
  let sourceReads = 0;
  await page.route(`**/api/v1/repos/${repositoryId}/pulls/${pullId}/source-status`, async (route) => {
    sourceReads++;
    await pendingSource;
    return route.fulfill({ json: { state: 'current', head_revision: source } });
  });
  let releaseCheck = () => {};
  const pendingCheck = new Promise<void>((resolve) => { releaseCheck = resolve; });
  await page.route(mergeURL, async (route) => {
    if (route.request().method() === 'GET') {
      checks++;
      await pendingCheck;
      return route.fulfill({ json: { state: 'ready' } });
    }
    expect(route.request().method()).toBe('POST');
    expect(route.request().headers()['x-csrf-token']).toBe('fixture-csrf');
    expect(route.request().postDataJSON()).toEqual({ head_revision: source });
    writes++;
    runtime.confirm();
    return route.fulfill({ json: { state: 'merged', revision } });
  });
  await page.goto(location);
  const merge = page.getByRole('region', { name: 'Merge', exact: true });
  await expect.poll(() => sourceReads).toBe(1);
  expect(checks).toBe(0);
  releaseSource();
  await expect.poll(() => checks).toBe(1);
  await expect(merge.getByRole('status')).toContainText('Checking merge status');
  await expect(merge.getByRole('button', { name: 'Merge pull request' })).toHaveCount(0);
  await expect(merge.getByText('Not checked', { exact: true })).toHaveCount(0);
  expect(writes).toBe(0);
  releaseCheck();
  await expect(merge.getByText('Merge requirements met', { exact: true })).toBeVisible();
  const discussion = page.getByRole('region', { name: 'Discussion' });
  await discussion
    .getByRole('textbox', { name: 'Write a comment or review' })
    .fill('**Peer review draft**');
  await merge.getByRole('button', { name: 'Merge pull request' }).click();
  const confirmation = page.getByRole('dialog', {
    name: 'Merge this pull request?',
  });
  await expect(
    confirmation.getByRole('button', { name: 'Cancel' }),
  ).toBeFocused();
  await expect(confirmation).toContainText(source);
  await expect(confirmation).toContainText(target);
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(
    390,
  );
  await page.keyboard.press('Escape');
  expect(writes).toBe(0);
  await merge.getByRole('button', { name: 'Merge pull request' }).click();
  const initialDetailLoads = runtime.detailLoads();
  await confirmation.getByRole('button', { name: 'Confirm merge' }).click();
  await expect(merge.getByText(revision, { exact: true })).toBeVisible();
  await expect(
    discussion.getByRole('textbox', { name: 'Write a comment', exact: true }),
  ).toHaveValue('**Peer review draft**');
  await expect(discussion.getByRole('button', { name: 'Approve' })).toHaveCount(
    0,
  );
  await expect(
    merge.getByRole('button', { name: 'Merge pull request' }),
  ).toHaveCount(0);
  expect(checks).toBe(1);
  expect(writes).toBe(1);
  expect(runtime.detailLoads()).toBe(initialDetailLoads + 1);
});

test('production surface sends source branch deletion with a direct merge', async ({ page, context, baseURL }) => {
  if (!baseURL) throw new Error('Preview URL required');
  await context.addCookies([{ name: 'sourcelab_csrf', value: 'fixture-csrf', url: baseURL }]);
  const runtime = await workspace(page, true, true);
  let mergeBody: unknown;
  const releaseMerge = Promise.withResolvers<void>();
  await page.route(mergeURL, async (route) => {
    if (route.request().method() === 'GET') return route.fulfill({ json: { state: 'ready' } });
    expect(route.request().headers()['x-csrf-token']).toBe('fixture-csrf');
    mergeBody = route.request().postDataJSON();
    await releaseMerge.promise;
    runtime.confirm();
    return route.fulfill({ json: { state: 'merged', revision, source_branch_deleted: true } });
  });
  await page.goto(location);
  const merge = page.getByRole('region', { name: 'Merge', exact: true });
  await merge.getByRole('button', { name: 'Merge pull request' }).click();
  const confirmation = page.getByRole('dialog', { name: 'Merge this pull request?' });
  const option = confirmation.getByRole('checkbox', { name: 'Delete the source branch after merging' });
  await expect(option).not.toBeChecked();
  await option.check();
  await confirmation.getByRole('button', { name: 'Confirm merge' }).click();
  await expect(merge.getByRole('status')).toContainText('Verifying and merging');

  // Keep the detail refresh in flight after Lore has confirmed the merge.
  const releaseDetail = Promise.withResolvers<void>();
  await page.route(detailURL, async (route) => {
    await releaseDetail.promise;
    await route.fallback();
  }, { times: 1 });
  const refresh = page.waitForRequest(detailURL);
  const closePull = page.getByRole('button', { name: 'Close pull request' });
  releaseMerge.resolve();
  await refresh;
  try {
    await expect(merge.getByText('This pull request was merged')).toBeVisible();
    await expect(merge.getByRole('status')).toContainText('was deleted');
    await expect(merge).not.toContainText('Verifying and merging');
    await expect(closePull).toBeDisabled();
  } finally {
    releaseDetail.resolve();
  }
  await expect(closePull).toHaveCount(0);
  await expect(merge.getByRole('status')).toContainText('was deleted');
  await expect(merge.getByRole('button', { name: 'Delete source branch' })).toHaveCount(0);
  expect(mergeBody).toEqual({ head_revision: source, delete_source_branch: true });
});

for (const width of [1440, 390]) {
  test(`production surface: effective merge retention keeps the source without blocking the merge at ${width}px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    const runtime = await workspace(page, true, true);
    let mergeBody: unknown;
    await page.route(mergeURL, async (route) => {
      if (route.request().method() === 'GET') return route.fulfill({ json: { state: 'ready', retain_source_branch: true } });
      mergeBody = route.request().postDataJSON();
      runtime.confirm();
      return route.fulfill({ json: { state: 'merged', revision } });
    });
    await page.goto(location);
    const merge = page.getByRole('region', { name: 'Merge', exact: true });
    await merge.getByRole('button', { name: 'Merge pull request' }).click();
    const confirmation = page.getByRole('dialog', { name: 'Merge this pull request?' });
    await expect(confirmation.getByText('This repository’s merge policy keeps the source branch.')).toBeVisible();
    await expect(confirmation.getByRole('checkbox', { name: 'Delete the source branch after merging' })).toHaveCount(0);
    await confirmation.getByRole('button', { name: 'Confirm merge' }).click();
    await expect(merge.getByText('This pull request was merged')).toBeVisible();
    expect(mergeBody).toEqual({ head_revision: source });
    await expect(merge.getByRole('button', { name: 'Delete source branch', exact: true })).toBeVisible();
  });
}

test('production surface: a stale deletion choice is denied and can be retried with the branch kept', async ({ page }) => {
  const runtime = await workspace(page, true, true);
  const allowRecheck = Promise.withResolvers<void>();
  const writes: unknown[] = [];
  await page.route(mergeURL, async (route) => {
    if (route.request().method() === 'GET') {
      if (writes.length > 0) await allowRecheck.promise;
      return route.fulfill({ json: { state: 'ready', retain_source_branch: writes.length > 0 } });
    }
    writes.push(route.request().postDataJSON());
    if (writes.length === 1) {
      return route.fulfill({ status: 403, json: { error: 'This repository’s merge policy keeps the source branch.' } });
    }
    runtime.confirm();
    return route.fulfill({ json: { state: 'merged', revision } });
  });
  await page.goto(location);
  const merge = page.getByRole('region', { name: 'Merge', exact: true });
  const mergeButton = merge.getByRole('button', { name: 'Merge pull request' });
  const confirmation = page.getByRole('dialog', { name: 'Merge this pull request?' });
  const deletion = confirmation.getByRole('checkbox', { name: 'Delete the source branch after merging' });
  await mergeButton.click();
  await deletion.check();
  await confirmation.getByRole('button', { name: 'Confirm merge' }).click();
  try {
    await expect(merge.getByRole('alert')).toContainText('This repository’s merge policy keeps the source branch.');
    await expect(merge.getByText('This pull request was merged')).toHaveCount(0);
    expect(writes).toEqual([{ head_revision: source, delete_source_branch: true }]);
  } finally {
    allowRecheck.resolve();
  }
  await mergeButton.click();
  await expect(confirmation.getByText('This repository’s merge policy keeps the source branch.')).toBeVisible();
  await expect(deletion).toHaveCount(0);
  await confirmation.getByRole('button', { name: 'Confirm merge' }).click();
  await expect(merge.getByText('This pull request was merged')).toBeVisible();
  expect(writes).toEqual([{ head_revision: source, delete_source_branch: true }, { head_revision: source }]);
});

test('production surface can delete the source branch after merging', async ({ page, context, baseURL }) => {
  if (!baseURL) throw new Error('Preview URL required');
  await context.addCookies([{ name: 'sourcelab_csrf', value: 'fixture-csrf', url: baseURL }]);
  const runtime = await workspace(page, true, true);
  let mergeBody: unknown;
  await page.route(mergeURL, (route) => {
    if (route.request().method() === 'GET') return route.fulfill({ json: { state: 'ready' } });
    mergeBody = route.request().postDataJSON();
    runtime.confirm();
    return route.fulfill({ json: { state: 'merged', revision } });
  });
  let archiveBody: unknown;
  let archives = 0;
  const releaseArchive = Promise.withResolvers<void>();
  await page.route(`**/api/v1/repos/${repositoryId}/branches/${sourceBranchId}/archive`, async (route) => {
    expect(route.request().method()).toBe('POST');
    expect(route.request().headers()['x-csrf-token']).toBe('fixture-csrf');
    archiveBody = route.request().postDataJSON();
    archives++;
    await releaseArchive.promise;
    return route.fulfill({ status: 204 });
  });
  await page.goto(location);
  const merge = page.getByRole('region', { name: 'Merge', exact: true });
  await merge.getByRole('button', { name: 'Merge pull request' }).click();
  const confirmation = page.getByRole('dialog', { name: 'Merge this pull request?' });
  await confirmation.getByRole('button', { name: 'Confirm merge' }).click();
  await expect(merge.getByText('This pull request was merged')).toBeVisible();
  expect(mergeBody).toEqual({ head_revision: source });
  const deleteButton = merge.getByRole('button', { name: 'Delete source branch' });
  await expect(deleteButton).toBeVisible();
  await deleteButton.click();
  const deleteDialog = page.getByRole('dialog', { name: 'Delete source branch?' });
  await expect(deleteDialog.getByRole('button', { name: 'Cancel' })).toBeFocused();
  await deleteDialog.getByRole('button', { name: 'Delete branch' }).click();
  await expect(merge.getByRole('status')).toContainText('Deleting source branch');
  releaseArchive.resolve();
  await expect(merge.getByRole('status')).toContainText('was deleted');
  await expect(deleteButton).toHaveCount(0);
  expect(archiveBody).toEqual({ revision: source });
  expect(archives).toBe(1);
});

test('production surface stops offering deletion when the reviewed source branch changes', async ({ page, context, baseURL }) => {
  if (!baseURL) throw new Error('Preview URL required');
  await context.addCookies([{ name: 'sourcelab_csrf', value: 'fixture-csrf', url: baseURL }]);
  const runtime = await workspace(page);
  runtime.confirm();
  let eligible = true;
  await page.route(detailURL, (route) => route.fulfill({
    json: {
      ...details,
      state: 'merged',
      can_merge: false,
      can_change_state: false,
      merged_revision: revision,
      can_delete_source_branch: eligible,
      source_branch_id: sourceBranchId,
    },
  }));
  await page.route(`**/api/v1/repos/${repositoryId}/branches/${sourceBranchId}/archive`, (route) => {
    expect(route.request().method()).toBe('POST');
    expect(route.request().postDataJSON()).toEqual({ revision: source });
    eligible = false;
    return route.fulfill({ status: 409, json: { message: 'The reviewed source branch has changed.' } });
  });
  await page.goto(location);
  const merge = page.getByRole('region', { name: 'Merge', exact: true });
  const deleteButton = merge.getByRole('button', { name: 'Delete source branch', exact: true });
  await deleteButton.click();
  const dialog = page.getByRole('dialog', { name: 'Delete source branch?', exact: true });
  const refresh = page.waitForResponse((response) => response.url().endsWith(detailURL.slice(2)) && response.status() === 200);
  await dialog.getByRole('button', { name: 'Delete branch', exact: true }).click();
  expect((await (await refresh).json()).can_delete_source_branch).toBe(false);
  await expect(dialog).toHaveCount(0);
  await expect(merge.getByRole('alert')).toContainText('The source branch could not be deleted');
  await expect(deleteButton).toHaveCount(0);
  await expect(merge.getByText('This pull request was merged into')).toBeVisible();
});

test('production surface sends source branch deletion with a queued merge', async ({ page, context, baseURL }) => {
  if (!baseURL) throw new Error('Preview URL required');
  await context.addCookies([{ name: 'sourcelab_csrf', value: 'fixture-csrf', url: baseURL }]);
  const runtime = await workspace(page, true, true);
  let queueBody: unknown;
  const job = { id: 'job-delete', state: 'merged', can_cancel: false, revision, source_branch_deleted: true };
  await page.route(mergeURL, (route) => {
    expect(route.request().method()).toBe('GET');
    return route.fulfill({ json: { state: 'ready' } });
  });
  await page.route(mergeJobURL, (route) => {
    if (route.request().method() === 'GET') return route.fulfill({ json: { enabled: true, job: null } });
    expect(route.request().method()).toBe('POST');
    expect(route.request().headers()['x-csrf-token']).toBe('fixture-csrf');
    queueBody = route.request().postDataJSON();
    runtime.confirm();
    return route.fulfill({ status: 202, json: { enabled: true, job } });
  });
  await page.goto(location);
  const merge = page.getByRole('region', { name: 'Merge', exact: true });
  await merge.getByRole('button', { name: 'Queue merge' }).click();
  const confirmation = page.getByRole('dialog', { name: 'Queue this merge?' });
  await confirmation.getByRole('checkbox', { name: 'Delete the source branch after merging' }).check();
  await confirmation.getByRole('button', { name: 'Confirm queue' }).click();
  await expect(merge.getByText('This pull request was merged')).toBeVisible();
  await expect(merge.getByRole('status')).toContainText('was deleted');
  await expect(merge.getByRole('button', { name: 'Delete source branch' })).toHaveCount(0);
  expect(queueBody).toEqual({ head_revision: source, base_revision: target, delete_source_branch: true });
});

test('production surface does not expose a merge for blockers or viewers without permission', async ({
  page,
}) => {
  await workspace(page);
  let scans = 0;
  await page.route(mergeURL, (route) => {
    expect(route.request().method()).toBe('GET');
    scans++;
    return route.fulfill({
      json: {
        state: 'blocked',
        reason:
          'The target branch moved. Open a new pull request to update the pinned revisions.',
      },
    });
  });
  await page.goto(location);
  const merge = page.getByRole('region', { name: 'Merge', exact: true });
  await expect(merge.getByText('Blocked', { exact: true })).toBeVisible();
  await expect(merge.getByText(/The target branch moved/)).toBeVisible();
  await expect(
    merge.getByRole('button', { name: 'Merge pull request' }),
  ).toHaveCount(0);
  await workspace(page, false);
  await page.reload();
  await expect(
    page.getByRole('heading', { name: details.title }),
  ).toBeVisible();
  await expect(merge).toHaveCount(0);
  expect(scans).toBe(1);
});

for (const width of [390, 1440]) {
  test(`production surface shows Ready to merge only after Lore confirms the exact reviewed files at ${width}px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    await workspace(page);
    let conflictState: 'clean' | 'conflicting' = 'clean';
    let checkedHead = revision;
    await page.route(mergeURL, (route) => {
      expect(route.request().method()).toBe('GET');
      return route.fulfill({ json: { state: 'ready' } });
    });
    await page.route(`${mergeURL.replace(/\/merge$/, '')}/conflicts`, (route) => {
      expect(route.request().method()).toBe('GET');
      return route.fulfill({ json: {
        state: conflictState, base_revision: target, head_revision: checkedHead,
        count: conflictState === 'clean' ? 0 : 1, paths: conflictState === 'clean' ? [] : ['Content/Map.umap'],
        detail: 'Result for the supplied revisions.',
      } });
    });
    await page.goto(location);
    const merge = page.getByRole('region', { name: 'Merge', exact: true });
    const conflicts = page.getByRole('region', { name: 'Lore merge conflicts' });
    const ready = merge.getByText('Ready to merge', { exact: true });
    await expect(merge.getByRole('button', { name: 'Check merge status' })).toHaveCount(0);
    await expect(merge.getByText('Merge requirements met', { exact: true })).toBeVisible();
    await expect(ready).toHaveCount(0);
    await expect(conflicts.getByText('Conflict check is out of date')).toBeVisible();
    checkedHead = source;
    await conflicts.getByRole('button', { name: 'Recheck conflicts' }).click();
    await expect(ready).toBeVisible();
    await expect(merge.getByRole('button', { name: 'Merge pull request' })).toBeEnabled();
    conflictState = 'conflicting';
    await conflicts.getByRole('button', { name: 'Recheck conflicts' }).click();
    await expect(merge.getByText('File conflicts block merge', { exact: true })).toBeVisible();
    await expect(ready).toHaveCount(0);
    await expect(merge.getByRole('button', { name: 'Merge pull request' })).toHaveCount(0);
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
  });
}

test('production surface requires a rescan after an uncertain merge before completing recovery', async ({
  page,
}) => {
  const runtime = await workspace(page);
  let posts = 0;
  let checks = 0;
  await page.route(mergeURL, (route) => {
    if (route.request().method() === 'GET') {
      checks++;
      return route.fulfill({
        json: checks === 1 ? { state: 'ready' } : { state: 'merged', revision },
      });
    }
    posts++;
    if (posts === 1)
      return route.fulfill({
        status: 503,
        json: { error: 'The Lore response was lost.' },
      });
    runtime.confirm();
    return route.fulfill({ json: { state: 'merged', revision } });
  });
  await page.goto(location);
  const merge = page.getByRole('region', { name: 'Merge', exact: true });
  await merge.getByRole('button', { name: 'Merge pull request' }).click();
  await page.getByRole('button', { name: 'Confirm merge' }).click();
  await expect(merge.getByRole('button', { name: 'Check merge status' })).toHaveCount(0);
  await expect(merge.getByRole('button', { name: 'Merge pull request' })).toHaveCount(0);
  await expect(
    merge.getByText('Pending confirmation', { exact: true }),
  ).toBeVisible();
  expect(posts).toBe(1); // Only the read to reconcile the failed response was automatic.
  await merge.getByRole('button', { name: 'Finish recording merge' }).click();
  await page.getByRole('button', { name: 'Confirm recording' }).click();
  await expect(merge.getByText('Merged', { exact: true })).toBeVisible();
  expect(posts).toBe(2);
  expect(checks).toBe(2);
});

test('a review decision automatically updates merge readiness on the same revision', async ({ page, context, baseURL }) => {
  if (!baseURL) throw Error('Preview URL required');
  await context.addCookies([{ name: 'sourcelab_csrf', value: 'fixture-csrf', url: baseURL }]);
  await workspace(page);
  let approved = false;
  await page.route(`**/api/v1/user/work/pulls/${pullId}/discussion**`, (route) => {
    if (route.request().method() === 'GET') {
      return route.fulfill({ json: {
        items: [], can_comment: true, can_review: true, next_offset: null,
        summary: { approved: Number(approved), changes_requested: 0 },
      } });
    }
    const review = route.request().postDataJSON();
    expect(review.head_revision).toBe(source);
    expect(review.verdict).toBe('approve');
    approved = true;
    return route.fulfill({ status: 201, json: {
      ...review, id: reviewId, author_id: userId, author: 'fern', occurred_at: timestamp,
    } });
  });
  await page.route(mergeURL, (route) => {
    expect(route.request().method()).toBe('GET');
    return route.fulfill({ json: approved
      ? { state: 'ready' }
      : { state: 'blocked', reason: 'Independent approval is required.' } });
  });
  await page.goto(location);
  const merge = page.getByRole('region', { name: 'Merge', exact: true });
  await expect(merge.getByText('Independent approval is required.')).toBeVisible();
  await page.getByRole('button', { name: 'Approve', exact: true }).click();
  await expect(merge.getByRole('button', { name: 'Merge pull request' })).toBeEnabled();
  await expect(merge.getByRole('button', { name: 'Check merge status' })).toHaveCount(0);
});

test('production surface explicitly refreshes a mirror resolution branch without losing discussion drafts', async ({
  page, context, baseURL,
}) => {
  if (!baseURL) throw Error('Preview URL required');
  await context.addCookies([{ name: 'sourcelab_csrf', value: 'mirror-csrf', url: baseURL }]);
  const runtime = await workspace(page);
  let posts = 0;
  let reviewPin: string | undefined;
  await page.route(`**/api/v1/user/work/pulls/${pullId}/discussion`, (route) => {
    const decision = route.request().postDataJSON();
    reviewPin = decision.head_revision;
    return route.fulfill({ json: {
      id: reviewId, author_id: userId, author: 'fern', body: decision.body, kind: 'review', verdict: 'approve', occurred_at: timestamp,
    } });
  });
  await page.route(mergeURL, (route) => route.fulfill({
    json: { state: 'blocked', reason: 'Resolution branch moved.', can_refresh_mirror: true },
  }));
  await page.route(`**/api/v1/repos/${repositoryId}/pulls/${pullId}/refresh-mirror`, (route) => {
    expect(route.request().method()).toBe('POST');
    expect(route.request().headers()['x-csrf-token']).toBe('mirror-csrf');
    expect(route.request().postData()).toBeNull();
    posts++;
    runtime.repin();
    return route.fulfill({ json: { state: 'blocked', reason: 'Independent approvals required: 0 of 1 received.', head_revision: revision } });
  });
  const comparePins: string[] = [];
  await page.route(`**/api/v1/repos/${repositoryId}/compare?*`, (route) => {
    comparePins.push(route.request().url());
    const pins = new URL(route.request().url()).searchParams;
    return route.fulfill({ json: { base: pins.get('base'), head: pins.get('head'), files: [], files_changed: 0, additions: 0, deletions: 0 } });
  });
  await page.goto(location);
  const merge = page.getByRole('region', { name: 'Merge', exact: true });
  const refresh = merge.getByRole('button', { name: 'Refresh resolution branch' });
  await page.getByRole('button', { name: 'Changes', exact: true }).click();
  await expect.poll(() => comparePins.length).toBe(1);
  expect(comparePins[0]).toContain(source);
  await page.getByRole('button', { name: 'Conversation', exact: true }).click();
  const draft = page.getByRole('textbox', { name: /Write a comment/ });
  await draft.fill('**In-progress concern**');
  await expect(refresh).toBeVisible();
  await expect(merge.getByText(/Push the resolved changes/)).toContainText('requires new approvals');
  expect(posts).toBe(0);
  await refresh.click();
  await expect(merge.getByText(/Resolution branch refreshed/)).toBeVisible();
  await expect(merge.getByText(/Independent approvals required: 0 of 1/)).toBeVisible();
  await expect(draft).toHaveValue('**In-progress concern**');
  await expect(page.getByRole('region', { name: 'Discussion' }).getByText('0 approved', { exact: true })).toBeVisible();
  await expect(refresh).toHaveCount(0);
  expect(posts).toBe(1);
  expect(runtime.detailLoads()).toBe(2);
  await page.getByRole('button', { name: 'Changes', exact: true }).click();
  await expect.poll(() => comparePins.length).toBe(2);
  expect(comparePins[1]).toContain(revision);
  await page.getByRole('button', { name: 'Conversation', exact: true }).click();
  await page.getByRole('region', { name: 'Discussion' }).getByRole('button', { name: 'Approve', exact: true }).click();
  await expect.poll(() => reviewPin).toBe(revision);
});

test('production surface refreshes an ordinary source pin without merging and reloads the diff', async ({ page, context, baseURL }) => {
  if (!baseURL) throw Error('Preview URL required');
  await context.addCookies([{ name: 'sourcelab_csrf', value: 'source-refresh-csrf', url: baseURL }]);
  const runtime = await workspace(page);
  let posts = 0;
  const compared: (string | null)[] = [];
  await page.route(mergeURL, (route) => {
    expect(route.request().method()).toBe('GET');
    return route.fulfill({ json: posts === 0
      ? { state: 'blocked', reason: 'The source branch has new commits.', can_refresh_source: true }
      : { state: 'blocked', reason: 'Independent approvals required: 0 of 1 received.' } });
  });
  await page.route(`**/api/v1/repos/${repositoryId}/pulls/${pullId}/refresh-source`, (route) => {
    expect(route.request().method()).toBe('POST');
    expect(route.request().headers()['x-csrf-token']).toBe('source-refresh-csrf');
    expect(route.request().postDataJSON()).toEqual({ head_revision: source });
    posts++;
    runtime.repin();
    return route.fulfill({ json: { head_revision: revision } });
  });
  await page.route(`**/api/v1/repos/${repositoryId}/compare?*`, (route) => {
    const pins = new URL(route.request().url()).searchParams;
    compared.push(pins.get('head'));
    return route.fulfill({ json: { base: pins.get('base'), head: pins.get('head'), files: [], files_changed: 0, additions: 0, deletions: 0 } });
  });
  await page.goto(location);
  const merge = page.getByRole('region', { name: 'Merge', exact: true });
  const button = merge.getByRole('button', { name: 'Refresh source revision' });
  await page.getByRole('button', { name: 'Changes', exact: true }).click();
  await expect.poll(() => [...compared]).toEqual([source]);
  await page.getByRole('button', { name: 'Conversation', exact: true }).click();
  const draft = page.getByRole('textbox', { name: /Write a comment/ });
  await draft.fill('Keep this draft');
  await expect(button).toBeVisible();
  await expect(merge.getByRole('button', { name: 'Refresh resolution branch' })).toHaveCount(0);
  expect(posts).toBe(0);
  await button.click();
  await expect(merge.getByText('Source revision refreshed.', { exact: false })).toBeVisible();
  await expect(draft).toHaveValue('Keep this draft');
  expect(posts).toBe(1);
  await expect(merge.getByText('Independent approvals required: 0 of 1 received.')).toBeVisible();
  await page.getByRole('button', { name: 'Changes', exact: true }).click();
  await expect.poll(() => [...compared]).toEqual([source, revision]);
});

for (const [width, theme] of [[390, 'dark'], [1440, 'light']] as const) {
  test(`production surface creates and changes draft pull request readiness at ${width}px`, async ({ page, context, baseURL }) => {
    if (!baseURL) throw new Error('Preview URL required');
    await page.setViewportSize({ width, height: 900 });
    await page.emulateMedia({ colorScheme: theme });
    await context.addCookies([{ name: 'sourcelab_csrf', value: 'fixture-csrf', url: baseURL }]);
    const fixture = await workspace(page);
    const sourceBranch = 'a'.repeat(32);
    const targetBranch = 'b'.repeat(32);
    await page.route('**/api/v1/user/work/access?*', (route) => route.fulfill({ json: { items: [{
      id: repositoryId, kind: 'repository', title: 'sourcelab', repository: 'river/sourcelab', href: '/river/sourcelab',
      occurred_at: timestamp, repository_id: repositoryId, starred: false,
    }], next_offset: null } }));
    await page.route(`**/api/v1/repos/${repositoryId}/pull-branches`, (route) => route.fulfill({ json: [
      { id: sourceBranch, name: 'review-documentation', category: '', latest: source, archived: false },
      { id: targetBranch, name: 'main', category: '', latest: target, archived: false },
    ] }));
    let committedRequest = '';
    await page.route(`**/api/v1/repos/${repositoryId}/pulls`, (route) => {
      expect(route.request().method()).toBe('POST');
      expect(route.request().headers()['x-csrf-token']).toBe('fixture-csrf');
      const { request_id: requestId, ...body } = route.request().postDataJSON();
      expect(requestId).toMatch(/^[a-f0-9]{8}-[a-f0-9]{4}-4[a-f0-9]{3}-[89ab][a-f0-9]{3}-[a-f0-9]{12}$/);
      expect(body).toEqual({ title: 'Draft docs', description: '', source: sourceBranch, target: targetBranch, draft: true });
      if (!committedRequest) {
        committedRequest = requestId;
        fixture.createDraft();
        return route.fulfill({ status: 503, json: { error: 'Response was lost; retry the submission.' } });
      }
      expect(requestId).toBe(committedRequest);
      return route.fulfill({ status: 200, json: { id: pullId } });
    });
    await page.route(mergeURL, (route) => {
      expect(route.request().method()).toBe('GET');
      expect(fixture.draft()).toBe(false);
      return route.fulfill({ json: { state: 'ready' } });
    });

    await page.goto('/dashboard/pulls/new');
    await page.getByLabel('Repository', { exact: true }).selectOption(repositoryId);
    await page.getByLabel('Source branch').selectOption(sourceBranch);
    await page.getByLabel('Target branch').selectOption(targetBranch);
    await page.getByLabel('Title').fill('Draft docs');
    await page.getByRole('checkbox', { name: 'Create as a draft' }).check();
    await page.getByRole('button', { name: 'Create draft pull request' }).click();
    await expect(page.getByRole('alert')).toContainText('Response was lost; retry the submission.');
    await page.getByRole('button', { name: 'Create draft pull request' }).click();
    await expect(page).toHaveURL(new RegExp(pullId));
    const draftBanner = page.getByRole('region', { name: 'Draft pull request', exact: true });
    await expect(draftBanner.getByText('Work in progress.', { exact: false })).toBeVisible();
    await expect(page.getByRole('region', { name: 'Merge', exact: true })).toHaveCount(0);
    await expect(page.getByRole('button', { name: 'Mark ready for review' })).toHaveCount(1);
    await draftBanner.getByRole('button', { name: 'Mark ready for review' }).click();
    await expect(page.getByText('Pull request is ready for review.', { exact: true })).toBeVisible();
    await expect(page.getByText('Work in progress.', { exact: false })).toHaveCount(0);
    await expect(page.getByRole('button', { name: 'Merge pull request' })).toBeEnabled();
    await page.getByRole('button', { name: 'Convert to draft' }).click();
    await expect(page.getByText('Pull request converted to draft.')).toBeVisible();
    await expect(page.getByRole('button', { name: 'Mark ready for review' })).toBeVisible();
    await page.reload();
    await expect(page.getByText('Work in progress.', { exact: false })).toBeVisible();
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
  });
}

for (const width of [390, 1440]) {
  test(`production surface follows a queued merge across reload at ${width}px`, async ({ page, context, baseURL }) => {
    if (!baseURL) throw new Error('Preview URL required');
    await page.setViewportSize({ width, height: 900 });
    await page.emulateMedia({ colorScheme: width === 390 ? 'dark' : 'light' });
    await context.addCookies([{ name: 'sourcelab_csrf', value: 'fixture-csrf', url: baseURL }]);
    const runtime = await workspace(page);
    let job: { id: string; state: string; can_cancel: boolean; revision?: string } | null = null;
    let posts = 0;
    await page.route(mergeURL, (route) => {
      expect(route.request().method()).toBe('GET');
      return route.fulfill({ json: { state: 'ready' } });
    });
    await page.route(mergeJobURL, (route) => {
      if (route.request().method() !== 'GET') {
        expect(route.request().method()).toBe('POST');
        expect(route.request().headers()['x-csrf-token']).toBe('fixture-csrf');
        expect(route.request().postDataJSON()).toEqual({ head_revision: source, base_revision: target });
        posts++;
        job = { id: 'job-001', state: 'queued', can_cancel: true };
        return route.fulfill({ status: 202, json: { enabled: true, job } });
      }
      return route.fulfill({ json: { enabled: true, job } });
    });
    await page.goto(location);
    const merge = page.getByRole('region', { name: 'Merge', exact: true });
    await merge.getByRole('button', { name: 'Queue merge' }).click();
    await page.getByRole('button', { name: 'Confirm queue' }).click();
    await expect(merge.getByRole('status')).toContainText('Merge queued');
    await page.reload();
    await expect(merge.getByRole('status')).toContainText('Merge queued');
    const draft = page.getByRole('textbox', { name: /Write a comment/ });
    await draft.fill('Local review draft');
    job = { id: 'job-001', state: 'publishing', can_cancel: false };
    await expect(merge.getByRole('status')).toContainText('publishing');
    await expect(merge.getByRole('button', { name: 'Cancel queued merge' })).toHaveCount(0);
    await expect(merge.getByRole('button', { name: 'Queue merge' })).toHaveCount(0);
    await expect(draft).toHaveValue('Local review draft');
    runtime.confirm();
    job = { id: 'job-001', state: 'merged', can_cancel: false, revision };
    await expect(merge).toContainText('This pull request was merged');
    await expect(merge).toContainText(revision);
    await expect(draft).toHaveValue('Local review draft');
    expect(posts).toBe(1);
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(width);
  });
}

for (const width of [390, 1440]) {
  test(`explicitly waits for exact required checks and cancels at ${width}px`, async ({ page, context, baseURL }) => {
    if (!baseURL) throw new Error('Preview URL required');
    await page.setViewportSize({ width, height: 900 });
    await page.emulateMedia({ colorScheme: width === 390 ? 'dark' : 'light' });
    await context.addCookies([{ name: 'sourcelab_csrf', value: 'fixture-csrf', url: baseURL }]);
    await workspace(page);
    let job: { id: string; state: string; can_cancel: boolean } | null = null;
    let posts = 0;
    let deletes = 0;
    await page.route(mergeURL, (route) => {
      expect(route.request().method()).toBe('GET');
      return route.fulfill({ json: { state: 'blocked', reason: 'Required check is pending.', can_wait_for_required_checks: true } });
    });
    await page.route(`${mergeJobURL}**`, (route) => {
      const req = route.request();
      switch (req.method()) {
        case 'POST':
          expect(req.headers()['x-csrf-token']).toBe('fixture-csrf');
          expect(req.postDataJSON()).toEqual({ head_revision: source, base_revision: target, wait_for_required_checks: true });
          posts++;
          job = { id: 'explicit-wait', state: 'waiting_checks', can_cancel: true };
          return route.fulfill({ status: 202, json: { enabled: true, job } });
        case 'DELETE':
          expect(new URL(req.url()).searchParams.get('job_id')).toBe('explicit-wait');
          deletes++;
          job = { id: 'explicit-wait', state: 'cancelled', can_cancel: false };
          break;
        default:
          expect(req.method()).toBe('GET');
      }
      return route.fulfill({ json: { enabled: true, job } });
    });
    await page.goto(location);
    const merge = page.getByRole('region', { name: 'Merge', exact: true });
    await merge.getByRole('button', { name: 'Merge when checks pass', exact: true }).click();
    await expect(page.getByRole('dialog')).toContainText('up to 24 hours');
    expect(posts).toBe(0);
    await page.getByRole('button', { name: 'Confirm merge when checks pass' }).click();
    await expect(merge.getByRole('status')).toContainText('Waiting for required checks');
    await page.reload();
    await expect(merge.getByRole('status')).toContainText('Waiting for required checks');
    await merge.getByRole('button', { name: 'Cancel queued merge' }).click();
    await expect(merge.getByRole('status').filter({ hasText: 'Background merge cancelled.' })).toBeVisible();
    expect(posts).toBe(1);
    expect(deletes).toBe(1);
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(width);
  });
}

test('production surface scopes cancellation and refuses retry after an indeterminate outcome', async ({ page, context, baseURL }) => {
  if (!baseURL) throw new Error('Preview URL required');
  await context.addCookies([{ name: 'sourcelab_csrf', value: 'fixture-csrf', url: baseURL }]);
  await workspace(page);
  let state = 'queued';
  let deletes = 0;
  let readinessChecks = 0;
  await page.route(mergeURL, (route) => {
    expect(route.request().method()).toBe('GET');
    expect(state).toBe('cancelled');
    readinessChecks++;
    return route.fulfill({ json: { state: 'ready' } });
  });
  await page.route(`${mergeJobURL}**`, (route) => {
    if (route.request().method() === 'DELETE') {
      expect(new URL(route.request().url()).searchParams.get('job_id')).toBe('job-002');
      expect(route.request().headers()['x-csrf-token']).toBe('fixture-csrf');
      deletes++;
      state = 'cancelled';
    } else expect(route.request().method()).toBe('GET');
    return route.fulfill({ json: { enabled: false, job: { id: 'job-002', state, can_cancel: state === 'queued' } } });
  });
  await page.goto(location);
  const merge = page.getByRole('region', { name: 'Merge', exact: true });
  await merge.getByRole('button', { name: 'Cancel queued merge' }).click();
  await expect(merge.getByRole('status').filter({ hasText: 'Background merge cancelled.' })).toBeVisible();
  // Cancellation is shown before its automatic readiness check completes.
  // Keep the cancelled fixture in place until that check enables merging.
  await expect(merge.getByRole('button', { name: 'Merge pull request', exact: true })).toBeEnabled();
  expect(readinessChecks).toBe(1);
  expect(deletes).toBe(1);
  state = 'indeterminate';
  await page.reload();
  await expect(merge.getByRole('status')).toContainText('Do not retry');
  await expect(merge.getByRole('button')).toHaveCount(0);
  expect(readinessChecks).toBe(1);
  expect(deletes).toBe(1);
});

test('production surface requires a fresh background status before offering another merge', async ({ page }) => {
  await workspace(page);
  await page.route(mergeURL, (route) => {
    expect(route.request().method()).toBe('GET');
    return route.fulfill({ json: { state: 'ready' } });
  });
  let unavailable = true;
  await page.route(mergeJobURL, (route) => {
    expect(route.request().method()).toBe('GET');
    if (unavailable) return route.fulfill({ status: 503, json: { error: 'Unavailable' } });
    return route.fulfill({ json: { enabled: true, job: { id: 'job-003', state: 'failed', can_cancel: false } } });
  });
  await page.goto(location);
  const merge = page.getByRole('region', { name: 'Merge', exact: true });
  await expect(merge.getByRole('alert')).toContainText('Could not check background merge status');
  await expect(merge.getByRole('button', { name: 'Check merge status', exact: true })).toHaveCount(0);
  await expect(merge.getByRole('button', { name: 'Merge pull request' })).toHaveCount(0);
  unavailable = false;
  await merge.getByRole('button', { name: 'Recheck background status' }).click();
  await expect(merge.getByRole('status').filter({ hasText: 'Background merge failed.' })).toBeVisible();
  await expect(merge.getByRole('button', { name: 'Queue merge' })).toBeEnabled();
});

for (const [width, theme, canMerge] of [[390, 'dark', false], [1440, 'light', true]] as const) {
  test(`production surface observes native source movement without changing reviews at ${width}px`, async ({ page, context, baseURL }) => {
    if (!baseURL) throw Error('Preview URL required');
    await page.setViewportSize({ width, height: 900 });
    await page.emulateMedia({ colorScheme: theme });
    await context.addCookies([{ name: 'sourcelab_csrf', value: 'observation-csrf', url: baseURL }]);
    const runtime = await workspace(page, canMerge);
    let releaseObservation = () => {};
    const hold = new Promise<void>((resolve) => { releaseObservation = resolve; });
    let status: 'current' | 'moved' | 'unavailable' = 'moved';
    let pin = source;
    let posts = 0;
    const compared: (string | null)[] = [];
    await page.route(`**/api/v1/repos/${repositoryId}/pulls/${pullId}/source-status`, async (route) => {
      expect(route.request().method()).toBe('GET');
      await hold;
      return route.fulfill({ json: { state: status, head_revision: pin } });
    });
    await page.route(mergeURL, (route) => {
      expect(route.request().method()).toBe('GET');
      return route.fulfill({ json: { state: 'blocked', can_refresh_source: true } });
    });
    await page.route(`**/api/v1/repos/${repositoryId}/pulls/${pullId}/refresh-source`, (route) => {
      expect(route.request().method()).toBe('POST');
      expect(route.request().headers()['x-csrf-token']).toBe('observation-csrf');
      expect(route.request().postDataJSON()).toEqual({ head_revision: source });
      posts++;
      status = 'current';
      pin = revision;
      runtime.repin();
      return route.fulfill({ json: { head_revision: revision } });
    });
    await page.route(`**/api/v1/repos/${repositoryId}/compare?*`, (route) => {
      const pins = new URL(route.request().url()).searchParams;
      compared.push(pins.get('head'));
      return route.fulfill({ json: { base: pins.get('base'), head: pins.get('head'), files: [], files_changed: 0, additions: 0, deletions: 0 } });
    });
    await page.goto(location);
    await expect(page.getByRole('heading', { name: details.title })).toBeVisible();
    const observation = page.getByRole('complementary', { name: 'Pull request source branch' });
    await expect(observation.getByRole('status')).toContainText('Checking');
    await page.getByRole('button', { name: 'Changes', exact: true }).click();
    await expect.poll(() => [...compared]).toEqual([source]);
    releaseObservation();
    await expect(observation.getByRole('status')).toContainText('The source branch has moved.');
    await expect(observation.getByRole('link', { name: 'View repository branches' })).toHaveAttribute('href', '/river/sourcelab/branches');
    expect(posts).toBe(0);
    const refreshOptions = observation.getByRole('button', { name: 'Review refresh options' });
    if (canMerge) {
      await refreshOptions.click();
      const merge = page.getByRole('region', { name: 'Merge', exact: true });
      await expect(merge).toBeFocused();
      await expect(page.getByRole('region', { name: 'Discussion' }).getByText('1 approved', { exact: true })).toBeVisible();
      await merge.getByRole('button', { name: 'Refresh source revision' }).click();
      await expect(observation.getByRole('status')).toContainText('matched this pull request');
      await expect(page.getByRole('region', { name: 'Discussion' }).getByText('0 approved', { exact: true })).toBeVisible();
      await page.getByRole('button', { name: 'Changes', exact: true }).click();
      await expect.poll(() => [...compared]).toEqual([source, revision]);
      expect(posts).toBe(1);
    } else {
      await expect(refreshOptions).toHaveCount(0);
      status = 'unavailable';
      await observation.getByRole('button', { name: 'Check source again' }).click();
      await expect(observation.getByRole('status')).toContainText('could not verify');
      expect(compared).toEqual([source]);
      expect(posts).toBe(0);
    }
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
  });
}

for (const [width, theme] of [[390, 'dark'], [1440, 'light']] as const) {
  test(`production surface opens a pull request from Compare at ${width}px`, async ({ page, context, baseURL }) => {
    if (!baseURL) throw new Error('Preview URL required');
    await page.setViewportSize({ width, height: 900 });
    await page.emulateMedia({ colorScheme: theme });
    await context.addCookies([{ name: 'sourcelab_csrf', value: 'fixture-csrf', url: baseURL }]);
    await workspace(page);
    const repo = '/river/sourcelab';
    const api = `**/api/v1/repos/${repositoryId}`;
    const main = { id: 'a'.repeat(32), name: 'main', category: '', revision: target, current: false };
    const feature = { id: 'b'.repeat(32), name: 'documentation', category: 'review', revision: source, current: false };
    await page.route('**/api/v1/repos/by-path/river/sourcelab', (route) => route.fulfill({ json: {
      id: repositoryId, project_id: repositoryId, owner: 'river', slug: 'sourcelab', description: '', visibility: 'private',
      archived: false, issues_enabled: true, pulls_enabled: true,
      provisioning_state: 'active', lore_remote_name: 'river/sourcelab', lore_remote_url: null, created_at: timestamp,
    } }));
    await page.route(`${api}/permissions`, (route) => route.fulfill({ json: {
      can_view: true, can_write: true, can_admin: false, can_create_issue: true,
      archived: false, issues_enabled: true, pulls_enabled: true,
    } }));
    await page.route(`${api}/branch-catalog`, (route) => route.fulfill({ json: {
      branches: [main, feature], default_id: main.id, can_publish: true,
    } }));
    await page.route(`${api}/pull-branches`, (route) => route.fulfill({ json: [
      { ...main, latest: target }, { ...feature, latest: source },
    ] }));
    await page.route(`${api}/compare?*`, (route) => {
      const { searchParams } = new URL(route.request().url());
      return route.fulfill({ json: {
        base: searchParams.get('base'), head: searchParams.get('head'),
        files: [{ path: 'README.md', action: 'keep', patch: '@@ -1 +1 @@\n-old documentation\n+new documentation\n', binary: false, additions: 1, deletions: 1 }],
        files_changed: 1, additions: 1, deletions: 1,
      } });
    });
    let submitted = false;
    let mergeReads = 0;
    await page.route(mergeURL, (route) => {
      expect(submitted).toBe(true);
      expect(route.request().method()).toBe('GET');
      expect(route.request().headers()['x-sourcelab-merge-checklist']).toBe('1');
      mergeReads++;
      return route.fulfill({ json: { state: 'ready' } });
    });
    await page.route(`${api}/pulls`, (route) => {
      const request = route.request();
      expect(request.method()).toBe('POST');
      expect(request.postDataJSON()).toMatchObject({ title: 'Compare documentation', source: main.id, target: feature.id });
      submitted = true;
      return route.fulfill({ status: 201, json: { id: pullId } });
    });

    await page.goto(`${repo}/compare`);
    const link = page.getByRole('link', { name: 'New pull request', exact: true });
    await expect(link).toHaveAttribute('href', `${repo}/pulls/new?source=${feature.id}&target=${main.id}`);
    await expect(page.locator('.diff-line--add')).toContainText('new documentation');
    const green = theme === 'dark' ? '128, 213, 160' : '33, 110, 57';
    const red = theme === 'dark' ? '240, 120, 120' : '160, 44, 55';
    await expect(page.locator('.diff-line--add .diff-marker')).toHaveCSS('color', `rgb(${green})`);
    await expect(page.locator('.diff-line--delete .diff-marker')).toHaveCSS('color', `rgb(${red})`);
    await expect(page.locator('.compare-additions')).toHaveCSS('color', `rgb(${green})`);
    await expect(page.locator('.compare-deletions')).toHaveCSS('color', `rgb(${red})`);
    await page.getByRole('button', { name: 'Swap base and head' }).click();
    await expect(link).toHaveAttribute('href', `${repo}/pulls/new?source=${main.id}&target=${feature.id}`);
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
    await link.click();
    await expect(page.getByRole('heading', { name: 'New pull request', exact: true })).toBeVisible();
    await expect(page.getByLabel('Source branch')).toHaveValue(main.id);
    await expect(page.getByLabel('Target branch')).toHaveValue(feature.id);
    await expect(page.getByLabel('Repository', { exact: true })).toHaveCount(0);
    await page.getByLabel('Title').fill('Compare documentation');
    const create = page.getByRole('button', { name: 'Create pull request', exact: true });
    await expect(create).toHaveCSS('background-color', await themeToken(page, 'background-color', '--color-signal-1'));
    await expect(create).toHaveCSS('color', await themeToken(page, 'color', '--color-canvas'));
    await create.click();
    await expect(page).toHaveURL(`${baseURL}${repo}/pulls/${pullId}`);
    expect(submitted).toBe(true);
    await expect(page.getByRole('region', { name: 'Merge', exact: true }).getByText('Merge requirements met', { exact: true })).toBeVisible();
    expect(mergeReads).toBe(1);
  });
}

const conflictsURL = mergeURL.replace(/\/merge$/, '/conflicts');
const resolverURL = mergeURL.replace(/\/merge$/, '/resolve-conflicts');
const intro = 'package jobs\r\n\r\n' + '// shared context\r\n'.repeat(32);
const srcGuard = 'if guard {\r\n  log()\r\n}\r\n';
const tgtGuard = 'log()\r\n';
const sourceOnly = 'enableSourceMetrics()\r\n';
const targetOnly = 'enableTracing()\r\n';
const separator = `doWork()\r\n\t// ${'long context '.repeat(72)}\r\n${'doWork()\r\n'.repeat(6)}`;
const files = [
  { path: 'internal/jobs.go',
    source: intro + sourceOnly + srcGuard + separator + 'return true',
    target: intro + tgtGuard + separator + 'return false' + '\r\n' + targetOnly,
    segments: [
      { kind: 'clean', text: intro + sourceOnly },
      { kind: 'conflict', source: srcGuard, target: tgtGuard },
      { kind: 'clean', text: separator },
      { kind: 'conflict', source: 'return true', target: 'return false\r\n' },
      { kind: 'clean', text: targetOnly },
    ],
  },
  { path: 'README.md', source: 'Hello\n', target: '# Hello\n',
    segments: [{ kind: 'conflict', source: 'Hello\n', target: '# Hello\n' }] },
] as const;
async function resolutionWorkspace(page: Page, eligible = true) {
  const runtime = await workspace(page);
  let pinned = source;
  await page.route(mergeURL, async route => {
    expect(route.request().method()).toBe('GET'); // The editor never merges.
    return route.fulfill({ json: { state: 'blocked', reason: 'Review required.' } });
  });
  await page.route(conflictsURL, route => route.fulfill({ json: {
    state: pinned === source ? 'conflicting' : 'clean', base_revision: target, head_revision: pinned,
    count: pinned === source ? files.length : 0, paths: pinned === source ? files.map(f => f.path) : [],
    detail: 'Result for the reviewed revisions.', can_resolve: eligible && pinned === source,
  } }));
  return { repin() { runtime.repin(); pinned = revision; } };
}

for (const width of [390, 1440]) {
  test(`production surface: resolve text conflicts on the source branch without merging at ${width}px`, async ({ page, baseURL, context }) => {
    await page.setViewportSize({ width, height: 900 });
    if (!baseURL) throw new Error('Preview URL required');
    await context.addCookies([{ name: 'sourcelab_csrf', value: 'fixture-csrf', url: baseURL }]);
    await page.emulateMedia({ colorScheme: width === 390 ? 'dark' : 'light' });
    const runtime = await resolutionWorkspace(page);
    let writes = 0;
    await page.route(resolverURL, async route => {
      if (route.request().method() === 'GET') return route.fulfill({ json: { base_revision: target, head_revision: source, files } });
      expect(route.request().method()).toBe('POST');
      expect(route.request().headers()['x-csrf-token']).toBe('fixture-csrf');
      expect(route.request().postDataJSON()).toEqual({
        base_revision: target, head_revision: source, resolutions: [
          { path: files[0].path, content: intro + sourceOnly + srcGuard + separator + 'return false\r\n' + targetOnly }, { path: files[1].path, content: '# Hello, source and target\n' },
        ],
      });
      writes++;
      runtime.repin();
      return route.fulfill({ json: { state: 'refreshed', head_revision: revision } });
    });
    await page.goto(location);
    await page.getByRole('button', { name: 'Resolve conflicts' }).click();
    const editor = page.getByRole('dialog', { name: 'Resolve conflicts' });
    const save = editor.getByRole('button', { name: 'Save resolutions' });
    await expect(save).toBeDisabled();
    const result = editor.getByRole('region', { name: /(?:Result preview|Resolved content)/ });
    await expect(result).toHaveAccessibleName(/Result preview/);
    await expect(save).toBeInViewport();
    if (width === 390) {
      await editor.evaluate(el => el.scrollTop = el.scrollHeight);
      await expect(save).toBeInViewport();
      await editor.evaluate(el => el.scrollTop = 0);
    }
    await expect(result).toContainText(/<<<<<<< Source [^\n]*\nif guard/);
    const keyword = editor.getByRole('button', { name: 'Accept source for conflict 1' }).locator('.hljs-keyword');
    const sourcePane = editor.getByRole('region', {name:'Source', exact:true});
    const targetPane = editor.getByRole('region', {name:'Target', exact:true});
    await expect(sourcePane).toContainText('enableSourceMetrics()');
    await expect(targetPane).not.toContainText('enableSourceMetrics()');
    await expect(targetPane).toContainText('shared context');
    await expect(sourcePane).not.toContainText('enableTracing()');
    // One long source line scrolls within the pane, never the dialog.
    await expect.poll(() => sourcePane.evaluate(el => el.scrollWidth - el.clientWidth)).toBeGreaterThan(200);
    await sourcePane.evaluate(el => {el.scrollLeft = 190;});
    await expect.poll(() => sourcePane.evaluate(el => el.scrollLeft)).toBe(190);
    expect(await editor.evaluate(el => el.scrollWidth <= el.clientWidth)).toBe(true);
    await sourcePane.evaluate(el => {el.scrollLeft = 0;});
    await expect(keyword).toHaveText('if');
    if (width === 1440) {
      // Both ribbon endpoints match the actual changed rows. This fixture
      // deliberately has a three-line source change and a one-line target.
      await expect.poll(() => editor.evaluate(el => {
        const svg = el.querySelector('.links svg');
        const path = svg?.querySelector('path[data-hunk="0"]');
        const bounds = [...el.querySelectorAll('.block[data-hunk="0"]')].map(n => n.getBoundingClientRect());
        const numbers = path?.getAttribute('d')?.match(/-?[\d.]+/g)?.map(Number);
        if (!svg || !numbers || bounds.length !== 2) return false;
        const [lhs, rhs] = bounds;
        if (!lhs || !rhs || lhs.height <= rhs.height) return false;
        const top = svg.getBoundingClientRect().top;
        return [lhs.top,lhs.bottom,rhs.top,rhs.bottom].every((y,i) =>
          Math.abs(y - top - (numbers[[1,15,7,9].at(i) ?? -1] ?? Infinity)) <= 1);
      })).toBe(true);
      const arrow = editor.getByRole('button', {name:'Use source block 1'});
      await arrow.focus();
      await page.keyboard.press('Enter');
      await expect(editor.getByRole('button', {name:'Accept source for conflict 1'})).toHaveAttribute('aria-pressed','true');
    }
    await expect.poll(() => editor.evaluate(el => {
      const result = el.querySelector('.result')?.getBoundingClientRect();
      const footer = el.querySelector('footer')?.getBoundingClientRect();
      // Initial workspace exposes more than two actual lines of populated
      // result, not just its title behind a sticky footer.
      return Boolean(result && footer && Math.min(result.bottom, footer.top) - result.top >= 40);
    })).toBe(true);
    if (process.env.SOURCELAB_CONFLICT_SCREENSHOTS) {
      await page.screenshot({path:`${process.env.SOURCELAB_CONFLICT_SCREENSHOTS}/workspace-${width}.png`});
    }
    await expect(keyword).toHaveCSS('color', await themeToken(page, 'color', '--color-signal-1'));
    await expect(result.locator('.hljs-keyword').first()).toHaveText('package');
    await expect(result.locator('.hljs-comment').first()).toContainText('shared context');
    await expect(result).toContainText(/enableTracing/);
    await expect(editor.getByRole('heading', {name: 'Conflict 1 of 2'})).toBeVisible();
    await expect.poll(() => result.evaluate(e => e.scrollTop)).toBeGreaterThan(0);
    await expect(editor.getByRole('button', { name: 'Accept source for conflict 1' })).toContainText('if guard');
    await editor.getByRole('button', { name: 'Accept source for conflict 1' }).click();
    await expect(editor.getByRole('button', {name: 'Mark file resolved'})).toBeDisabled();
    await editor.getByRole('button', { name: 'Next conflict' }).click();
    const second = editor.getByRole('button', { name: 'Accept target for conflict 2' });
    const targetKeyword = second.locator('.hljs-keyword');
    await expect(second).toBeInViewport();
    await expect(second.locator('.number')).toHaveText('44');
    await expect(targetKeyword).toHaveText('return');
    await expect(targetKeyword).toHaveCSS('color', await themeToken(page, 'color', '--color-signal-1'));
    if (process.env.SOURCELAB_CONFLICT_SCREENSHOTS) {
      await page.screenshot({ path: `${process.env.SOURCELAB_CONFLICT_SCREENSHOTS}/conflict-go-${width}.png` });
    }
    await second.focus();
    await page.keyboard.press('Enter');
    await editor.getByRole('button', { name: 'Previous conflict' }).click();
    await expect(editor.getByRole('button', { name: 'Accept source for conflict 1' })).toHaveAttribute('aria-pressed','true');
    await editor.getByRole('button', { name: 'Mark file resolved' }).click();
    await expect(save).toBeDisabled();
    await editor.getByLabel('Conflicted file').selectOption({ label: files[1].path });
    await editor.getByRole('button', { name: 'Accept target for conflict 1' }).click();
    await expect(editor.locator('.pane [data-language="text"]')).toHaveCount(2);
    await expect(editor.locator('.pane [class^="hljs-"]')).toHaveCount(0);
    await editor.getByRole('button', { name: 'Edit entire result' }).click();
    const content = editor.getByRole('textbox', { name: /(?:Result preview|Resolved content)/ });
    await expect(content).toHaveValue('# Hello\n');
    await content.fill('# Hello, source and target\n');
    await page.keyboard.press('Escape');
    await editor.getByRole('button', { name: 'Keep editing' }).click();
    await expect(content).toHaveValue('# Hello, source and target\n');
    await editor.getByRole('button', { name: 'Preview edited result' }).click();
    await expect.poll(() => result.textContent()).toBe('# Hello, source and target\n');
    await editor.getByRole('button', { name: 'Continue editing' }).click();
    await expect(content).toBeFocused();
    await expect(content).toHaveValue('# Hello, source and target\n');
    expect(await editor.evaluate(e => e.scrollWidth <= e.clientWidth)).toBe(true);
    await editor.getByRole('button', { name: 'Mark file resolved' }).click();
    await save.click();
    await expect(editor).toHaveCount(0);
    await expect(page.getByRole('region', { name: 'Lore merge conflicts' })).toContainText('No file conflicts found');
    await expect(page.getByText('Resolution saved to the source branch. The pull request is still open.')).toBeVisible();
    expect(writes).toBe(1);
  });
}

test('production surface: stale conflict resolution keeps typed edits but disallows resubmission', async ({ page }) => {
  await resolutionWorkspace(page);
  let writes = 0;
  await page.route(resolverURL, route => {
    if (route.request().method() === 'GET') return route.fulfill({ json: { base_revision: target, head_revision: source, files } });
    writes++;
    return route.fulfill({ status: 409, json: { error: 'The source branch moved.' } });
  });
  await page.goto(location);
  await page.getByRole('button', { name: 'Resolve conflicts' }).click();
  const dialog = page.getByRole('dialog');
  await dialog.getByRole('button', { name: 'Edit entire result' }).click();
  await dialog.getByRole('textbox', { name: /(?:Result preview|Resolved content)/ }).fill('');
  await dialog.getByRole('button', { name: 'Mark empty file resolved' }).click();
  await dialog.getByLabel('Conflicted file').selectOption({ label: files[1].path });
  await dialog.getByRole('button', { name: 'Edit entire result' }).click();
  await dialog.getByRole('textbox', { name: /(?:Result preview|Resolved content)/ }).fill('my edit');
  await dialog.getByRole('button', { name: 'Mark file resolved' }).click();
  const save = dialog.getByRole('button', { name: 'Save resolutions' });
  await save.click();
  await expect(dialog.getByRole('alert')).toContainText('The source branch moved.');
  await expect(dialog.getByRole('textbox', { name: /(?:Result preview|Resolved content)/ })).toHaveValue('my edit');
  await expect(save).toBeDisabled();
  expect(writes).toBe(1);
});

for (const policy of ['ineligible', 'read-only'] as const) {
  test(`production surface: no conflict editor is offered for ${policy} conflicts`, async ({ page }) => {
    await resolutionWorkspace(page, policy !== 'ineligible');
    if (policy === 'read-only') {
      await page.route('**/api/v1/instance', route => route.fulfill({ json: {
        name: 'SourceLab', default_repository_visibility: 'private', allow_public_registration: true, read_only: true,
      } }));
    }
    // Resolve the checked report before inspecting its controls; the initial
    // static shell is not evidence about a signed-in caller's permissions.
    const [report] = await Promise.all([page.waitForResponse(conflictsURL), page.goto(location)]);
    expect(report.ok()).toBe(true);
    const panel = page.getByRole('region', { name: 'Lore merge conflicts' });
    await expect(panel).toContainText('2 conflicted files');
    await expect(panel.getByRole('button', { name: 'Resolve conflicts' })).toHaveCount(0);
  });
}

test('production surface: unsupported conflict previews show the server error and cannot save', async ({ page }) => {
  await resolutionWorkspace(page);
  await page.route(resolverURL, route => {
    expect(route.request().method()).toBe('GET');
    return route.fulfill({ status: 422, json: { error: 'The conflict contains a binary file.' } });
  });
  await page.goto(location);
  await page.getByRole('button', { name: 'Resolve conflicts' }).click();
  const editor = page.getByRole('dialog');
  await expect(editor.getByRole('alert')).toContainText('binary file');
  await expect(editor.getByRole('button', { name: 'Save resolutions' })).toHaveCount(0);
});

test('an ambiguous native hunk uses its exact alternate text without inventing ribbons or line numbers', async ({page}) => {
  await resolutionWorkspace(page);
  await page.route(conflictsURL, route => route.fulfill({json:{
    state:'conflicting',base_revision:target,head_revision:source,count:1,paths:['repeats.go'],can_resolve:true,detail:'Pinned ambiguous file.',
  }}));
  await page.route(resolverURL, route => route.fulfill({json:{base_revision:target,head_revision:source,files:[{
    path:'repeats.go', source:'go()\ngo()\n',target:'stop()\n',segments:[{kind:'conflict',source:'go()\n',target:'stop()\n'}]
  }]}}));
  await page.goto(location);
  await page.getByRole('button', {name:'Resolve conflicts'}).click();
  const dialog = page.getByRole('dialog');
  await expect(dialog.getByText(/cannot be placed uniquely/)).toBeVisible();
  await expect(dialog.getByRole('group', {name:'Merge workspace'})).toHaveCount(0);
  await dialog.getByRole('button',{name:'Accept source for conflict 1'}).click();
  await expect(dialog.getByRole('region',{name:/Resolved content/})).toHaveText('go()');
  await expect(dialog.getByRole('button', {name:'Mark file resolved'})).toBeEnabled();
});
