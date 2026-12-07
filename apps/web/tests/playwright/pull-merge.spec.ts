import { expect, type Page, test } from '@playwright/test';

const pullId = '00000000-0000-4000-8000-000000000064';
const userId = '00000000-0000-4000-8000-000000000062';
const repositoryId = '00000000-0000-4000-8000-000000000060';
const source =
  'fa11111111111111111111111111111111111111111111111111111111111111';
const target =
  'fb22222222222222222222222222222222222222222222222222222222222222';
const revision =
  'fc33333333333333333333333333333333333333333333333333333333333333';
const location = `/dashboard/pulls/${pullId}`;
const mergeURL = `**/api/v1/repos/${repositoryId}/pulls/${pullId}/merge`;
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

async function workspace(page: Page, authorized = true) {
  let merged = false;
  let detailLoads = 0;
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
  await page.route(`**/api/v1/user/work/pulls/${pullId}`, (route) => {
    detailLoads++;
    return route.fulfill({
      json: merged
        ? {
            ...details,
            state: 'merged',
            can_merge: false,
            can_change_state: false,
            merged_revision: revision,
          }
        : { ...details, can_merge: authorized },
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
          summary: { approved: 1, changes_requested: 0 },
        },
      }),
  );
  return {
    confirm: () => {
      merged = true;
    },
    detailLoads: () => detailLoads,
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
  await page.route(mergeURL, (route) => {
    if (route.request().method() === 'GET') {
      checks++;
      return route.fulfill({ json: { state: 'ready' } });
    }
    expect(route.request().method()).toBe('POST');
    expect(route.request().headers()['x-csrf-token']).toBe('fixture-csrf');
    expect(route.request().postData()).toBeNull();
    writes++;
    runtime.confirm();
    return route.fulfill({ json: { state: 'merged', revision } });
  });
  await page.goto(location);
  const merge = page.getByRole('region', { name: 'Merge', exact: true });
  await expect(
    merge.getByRole('button', { name: 'Check merge', exact: true }),
  ).toBeVisible();
  expect(checks).toBe(0);
  expect(writes).toBe(0);
  const discussion = page.getByRole('region', { name: 'Discussion' });
  await discussion
    .getByRole('textbox', { name: 'Write a comment or review' })
    .fill('**Peer review draft**');
  await merge.getByRole('button', { name: 'Check merge', exact: true }).click();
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
  expect(runtime.detailLoads()).toBe(2);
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
  await merge.getByRole('button', { name: 'Check merge', exact: true }).click();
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
  await merge.getByRole('button', { name: 'Check merge', exact: true }).click();
  await merge.getByRole('button', { name: 'Merge pull request' }).click();
  await page.getByRole('button', { name: 'Confirm merge' }).click();
  await expect(merge.getByRole('alert')).toContainText(
    'Check merge status before retrying.',
  );
  await expect(
    merge.getByRole('button', { name: 'Merge pull request' }),
  ).toHaveCount(0);
  await merge.getByRole('button', { name: 'Check merge status' }).click();
  await expect(
    merge.getByText('Pending confirmation', { exact: true }),
  ).toBeVisible();
  await merge.getByRole('button', { name: 'Finish recording merge' }).click();
  await page.getByRole('button', { name: 'Confirm recording' }).click();
  await expect(merge.getByText('Merged', { exact: true })).toBeVisible();
  expect(posts).toBe(2);
  expect(checks).toBe(2);
});
