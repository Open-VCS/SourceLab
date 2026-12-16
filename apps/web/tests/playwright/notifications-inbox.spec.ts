import { expect, type Page, test } from './fixture';

const inbox = '/dashboard/notifications';
const endpoint = '/api/v1/user/work/notifications';
const title = 'DocumentationForTheRenderingPipelineAndItsFallbackOnOlderPlatforms';
const secondTitle = 'Update the release checklist';
const user = {
  id: '00000000-0000-4000-8000-000000000101',
  username: 'river',
  email: 'river@example.test',
};
const item = {
  id: 'issue_opened:00000000-0000-4000-8000-000000000103',
  kind: 'issue_opened',
  title,
  actor: 'jade',
  repository: 'jade/renderer-tools',
  occurred_at: '2026-12-01T00:00:00Z',
  href: '/jade/renderer-tools/issues/00000000-0000-4000-8000-000000000103',
  read: false,
};
const second = {
  ...item,
  id: 'issue_opened:00000000-0000-4000-8000-000000000104',
  title: secondTitle,
  href: '/jade/renderer-tools/issues/00000000-0000-4000-8000-000000000104',
};

async function setupInbox(page: Page) {
  test.skip(test.info().project.name !== 'preview', 'Exercises the compiled app with controlled response timing.');
  await page.route('**/api/v1/auth/me', (route) => route.fulfill({ json: { user } }));
  let read = false;
  let requests = 0;
  const pending = Promise.withResolvers<204 | 500>();
  await page.route(`**${endpoint}?offset=0`, (route) => route.fulfill({
    json: { items: [{ ...item, read }, second], next_offset: null },
  }));
  await page.route(`**${endpoint}/issue_opened/*/read`, async (route) => {
    expect(route.request().method()).toBe('PUT');
    requests++;
    // Only the first mutation is delayed, so additional activations cannot
    // accidentally be counted as the intended retry after a failure.
    const status = requests === 1 ? await pending.promise : 204;
    if (status === 500) {
      await route.fulfill({ status, json: { error: 'Unable to record a read notification' } });
      return;
    }
    read = true;
    await route.fulfill({ status });
  });
  await page.goto(inbox);
  const row = page.getByRole('listitem').filter({ hasText: title });
  return {
    row,
    mark: row.getByRole('button', { name: /Mark.*as read/ }),
    titleLink: row.getByRole('link', { name: title, exact: true }),
    nextTitle: page.getByRole('link', { name: secondTitle, exact: true }),
    requests: () => requests,
    finish: pending.resolve,
  };
}

for (const width of [320, 390, 1440]) {
  for (const colorScheme of ['light', 'dark'] as const) {
    test(`retains inbox keyboard focus while marking notifications read at ${width}px in ${colorScheme}`, async ({ page }) => {
      await page.setViewportSize({ width, height: 830 });
      await page.emulateMedia({ colorScheme });
      const { row, mark, titleLink, nextTitle, requests, finish } = await setupInbox(page);
      try {
        await mark.press('Enter');
        await expect.poll(requests).toBe(1);
        await expect(mark).toBeFocused();
        await expect(mark).toHaveAttribute('aria-disabled', 'true');
        await mark.press('Enter');
        await mark.press('Space');
      } finally {
        finish(204);
      }
      await expect(row.getByText('Read', { exact: true })).toBeVisible();
      await expect(mark).toHaveCount(0);
      expect(requests()).toBe(1);
      await expect(titleLink).toBeFocused();
      await page.keyboard.press('Tab');
      await expect(nextTitle).toBeFocused();
      expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
      await page.reload();
      await expect(row.getByText('Read', { exact: true })).toBeVisible();
      await expect(titleLink).toHaveAttribute('href', item.href);
    });
  }
}

test('does not move focus back after the reader tabs past a pending action', async ({ page }) => {
  const { row, mark, nextTitle, requests, finish } = await setupInbox(page);
  try {
    await mark.press('Enter');
    await expect.poll(requests).toBe(1);
    await page.keyboard.press('Tab');
    await expect(nextTitle).toBeFocused();
  } finally {
    finish(204);
  }
  await expect(row.getByText('Read', { exact: true })).toBeVisible();
  await expect(nextTitle).toBeFocused();
});

test('keeps failed actions focused and retryable without marking them read prematurely', async ({ page }) => {
  const { row, mark, titleLink, requests, finish } = await setupInbox(page);
  try {
    await mark.press('Enter');
    await expect.poll(requests).toBe(1);
  } finally {
    finish(500);
  }
  await expect(page.getByRole('status')).toHaveText(/Could not mark this notification as read/);
  await expect(row.getByText('Read', { exact: true })).toHaveCount(0);
  await expect(mark).toBeFocused();
  await expect(mark).toBeEnabled();
  await page.keyboard.press('Enter');
  await expect(row.getByText('Read', { exact: true })).toBeVisible();
  await expect(titleLink).toBeFocused();
  expect(requests()).toBe(2);
});
