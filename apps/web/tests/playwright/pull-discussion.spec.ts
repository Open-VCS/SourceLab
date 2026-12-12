import { expect, test } from '@playwright/test';
import type {
  PullDiscussionDraft,
  PullDiscussionEvent,
} from '../../src/lib/api/work';

const pullId = '00000000-0000-4000-8000-000000000064';
const userId = '00000000-0000-4000-8000-000000000062';
const repositoryId = '00000000-0000-4000-8000-000000000060';
const timestamp = '2026-12-07T13:00:00Z';
const details = {
  id: pullId,
  kind: 'pull',
  state: 'open',
  title: 'Document repository review workflows',
  description: 'Please use the **official Lore client** for validation.',
  repository: 'river/versionlab',
  repository_id: repositoryId,
  repository_href: '/river/versionlab',
  href: `/dashboard/pulls/${pullId}`,
  occurred_at: timestamp,
  source_branch: 'review-documentation',
  target_branch: 'main',
  can_manage_people: false,
  assignees: [],
  reviewers: [{ id: userId, username: 'fern', pending: true }],
};

test('production surface previews pull feedback and submits a review using the discussion endpoint', async ({
  page,
  context,
  baseURL,
}) => {
  if (!baseURL) throw new Error('Preview server URL is required');
  await page.setViewportSize({ width: 390, height: 900 });
  await context.addCookies([
    { name: 'versionlab_csrf', value: 'fixture-csrf', url: baseURL },
  ]);
  const entries: PullDiscussionEvent[] = [];
  let latest: PullDiscussionDraft['verdict'] | undefined;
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
        name: 'VersionLab',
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
  await page.route('**/api/v1/user/work/todos/status?*', (route) =>
    route.fulfill({ json: { saved: false } }),
  );
  await page.route('**/api/v1/user/work/recent', (route) =>
    route.fulfill({ json: { recorded: true } }),
  );
  await page.route(`**/api/v1/user/work/pulls/${pullId}`, (route) =>
    route.fulfill({ json: details }),
  );
  await page.route(
    `**/api/v1/user/work/pulls/${pullId}/discussion**`,
    (route) => {
      if (route.request().method() === 'GET')
        return route.fulfill({
          json: {
            items: entries,
            next_offset: null,
            can_comment: true,
            can_review: true,
            summary: {
              approved: Number(latest === 'approve'),
              changes_requested: Number(latest === 'request_changes'),
            },
          },
        });
      const draft = route.request().postDataJSON() as PullDiscussionDraft;
      expect(route.request().headers()['x-csrf-token']).toBe('fixture-csrf');
      const item: PullDiscussionEvent = {
        ...draft,
        id: String(entries.length + 1),
        author_id: userId,
        author: 'fern',
        occurred_at: timestamp,
      };
      if (draft.kind === 'review') latest = draft.verdict;
      entries.push(item);
      return route.fulfill({ status: 201, json: item });
    },
  );

  await page.goto(details.href);
  await expect(
    page.getByRole('heading', { name: details.title }),
  ).toBeVisible();
  await expect(
    page.getByText('official Lore client', { exact: true }),
  ).toBeVisible();
  const discussion = page.getByRole('region', { name: 'Discussion' });
  await discussion
    .getByRole('textbox', { name: 'Write a comment or review' })
    .fill('**Please test** clone on Linux.');
  await discussion.getByRole('button', { name: 'Preview' }).click();
  await expect(
    discussion
      .getByRole('region', { name: 'Markdown preview' })
      .locator('strong'),
  ).toHaveText('Please test');
  await discussion.getByRole('button', { name: 'Request changes' }).click();
  await expect(
    discussion.getByText('1 changes requested', { exact: true }),
  ).toBeVisible();
  await expect(
    discussion.getByText('Please test', { exact: true }),
  ).toBeVisible();
  await discussion
    .getByRole('button', { name: 'Approve', exact: true })
    .click();
  await expect(
    discussion.getByText('1 approved', { exact: true }),
  ).toBeVisible();
  await expect(
    discussion.getByText('0 changes requested', { exact: true }),
  ).toBeVisible();
  expect(entries).toHaveLength(2);
  expect(entries[0]?.body).toBe('**Please test** clone on Linux.');
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(
    390,
  );
});
