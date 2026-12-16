import { expect, test, type Page } from './fixture';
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
  number: 1,
  title: 'Document repository review workflows',
  description: 'Please use the **official Lore client** for validation.',
  repository: 'river/sourcelab',
  repository_id: repositoryId,
  repository_href: '/river/sourcelab',
  href: `/dashboard/pulls/${pullId}`,
  occurred_at: timestamp,
  source_branch: 'review-documentation',
  target_branch: 'main',
  can_manage_people: false,
  assignees: [],
  reviewers: [{ id: userId, username: 'fern', pending: true }],
};

async function mockDiscussion(page: Page) {
  const entries: PullDiscussionEvent[] = [];
  let canReview = true;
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
            can_review: canReview,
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
  return {
    entries,
    restrictToComments: () => { canReview = false; },
  };
}

for (const width of [320, 390, 1440]) {
  test(`production surface previews pull feedback and submits a review using the discussion endpoint at ${width}px`, async ({
    page,
    context,
    baseURL,
  }) => {
    if (!baseURL) throw new Error('Preview server URL is required');
    await page.setViewportSize({ width, height: 900 });
    await page.emulateMedia({ colorScheme: width === 390 ? 'light' : 'dark' });
    await context.addCookies([
      { name: 'sourcelab_csrf', value: 'fixture-csrf', url: baseURL },
    ]);
    const { entries, restrictToComments } = await mockDiscussion(page);
    await page.goto(details.href);
    await expect(
      page.getByRole('heading', { name: details.title }),
    ).toBeVisible();
    await expect(page.getByText('#1', { exact: true })).toBeVisible();
    await expect(
      page.getByText('official Lore client', { exact: true }),
    ).toBeVisible();
    const discussion = page.getByRole('region', { name: 'Discussion' });
    const editor = discussion.getByRole('textbox', { name: 'Write a comment or review' });
    const toggle = discussion.getByRole('button', { name: 'Preview', exact: true });
    await editor.fill('Please test');
    const submit = discussion.getByRole('button', { name: 'Comment', exact: true });
    await expect(submit).toBeEnabled();
    expect(await discussion.locator('form').evaluate((form) => form.scrollWidth <= form.clientWidth)).toBe(true);
    await expect(discussion.getByRole('button', { name: 'Write', exact: true })).toHaveCount(0);
    await expect(toggle).toHaveAttribute('aria-pressed', 'false');
    const control = await toggle.boundingBox();
    const field = await editor.boundingBox();
    const action = await submit.boundingBox();
    if (!control || !field || !action) throw Error('Expected editor, preview control and comment action');
    expect(Math.abs(action.x + action.width - (field.x + field.width))).toBeLessThanOrEqual(2);
    expect(action.y).toBeGreaterThan(field.y + field.height);
    expect(Math.abs(control.x - field.x)).toBeLessThanOrEqual(8);
    expect(control.y + control.height).toBeLessThanOrEqual(field.y);
    await editor.selectText();
    await discussion.getByRole('button', { name: 'Bold' }).click();
    await expect(editor).toHaveValue('**Please test**');
    await editor.press('End');
    await editor.pressSequentially(' clone on Linux.');
    await toggle.press('Space');
    await expect(toggle).toHaveAttribute('aria-pressed', 'true');
    await expect(
      discussion
        .getByRole('region', { name: 'Markdown preview' })
        .locator('strong'),
    ).toHaveText('Please test');
    await toggle.press('Enter');
    await expect(editor).toBeFocused();
    await expect(editor).toHaveValue('**Please test** clone on Linux.');
    await toggle.click();
    await discussion.getByRole('button', { name: 'Request changes' }).click();
    await expect(toggle).toHaveAttribute('aria-pressed', 'false');
    await expect(editor).toHaveValue('');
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
    restrictToComments();
    await page.reload();
    const commenter = discussion.getByRole('textbox', { name: 'Write a comment', exact: true });
    await commenter.fill('Confirmed on `Linux`.');
    await expect(discussion.getByRole('button', { name: 'Approve' })).toHaveCount(0);
    await toggle.click();
    await expect(discussion.getByRole('region', { name: 'Markdown preview' }).locator('code')).toHaveText('Linux');
    await submit.click();
    await expect(discussion.getByRole('list', { name: 'Your recent submissions' }).locator('code')).toHaveText('Linux');
    expect(entries[2]).toMatchObject({ kind: 'comment', body: 'Confirmed on `Linux`.', verdict: 'comment' });
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(
      width,
    );
  });
}
