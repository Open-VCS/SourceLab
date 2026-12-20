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

const older = {
  ...item,
  id: 'issue_opened:00000000-0000-4000-8000-000000000106',
  title: 'Earlier notification from the rendering team',
  href: '/jade/renderer-tools/issues/00000000-0000-4000-8000-000000000106',
  occurred_at: '2026-11-30T00:00:00Z',
};

const oldest = {
  ...older,
  id: 'issue_opened:00000000-0000-4000-8000-000000000107',
  title: 'Oldest notification',
  href: '/jade/renderer-tools/issues/00000000-0000-4000-8000-000000000107',
  occurred_at: '2026-11-29T00:00:00Z',
};

async function setupPages(page: Page, action: 'refresh' | 'older', response: 'success' | 'error' | 'empty' = 'success') {
  test.skip(test.info().project.name !== 'preview', 'Exercises the compiled inbox with controlled response timing.');
  await page.route('**/api/v1/auth/me', (route) => route.fulfill({ json: { user } }));
  const hold = Promise.withResolvers<void>();
  const offsets: number[] = [];
  await page.route(`**${endpoint}?offset=*`, async (route) => {
    expect(route.request().method()).toBe('GET');
    const offset = Number(new URL(route.request().url()).searchParams.get('offset'));
    offsets.push(offset);
    const waiting = offsets.length === 2 && offset === (action === 'refresh' ? 0 : 25);
    if (waiting) {
      await hold.promise;
      if (response === 'error') {
        await route.fulfill({ status: 503, json: { error: 'Notifications temporarily unavailable' } });
        return;
      }
    }
    if (offset === 0) {
      const items = offsets.length === 1 ? [item, second] : [older, item, second];
      await route.fulfill({ json: { items, next_offset: 25 } });
      return;
    }
    if (offset === 25) {
      // Repeat an overlapping row to exercise pagination's de-duplication.
      await route.fulfill({ json: { items: response === 'empty' ? [second] : [second, older], next_offset: response === 'empty' ? null : 50 } });
      return;
    }
    expect(offset).toBe(50);
    await route.fulfill({ json: { items: [oldest], next_offset: null } });
  });
  await page.goto(inbox);
  const links = page.getByRole('listitem').getByRole('link');
  await expect(links).toHaveText([title, secondTitle]);
  return {
    links,
    offsets,
    release: hold.resolve,
    refresh: page.getByRole('button', { name: 'Refresh', exact: true }),
    more: page.getByRole('button', { name: 'Load older notifications' }),
  };
}

for (const [width, colorScheme] of [[320, 'dark'], [390, 'light'], [1440, 'dark']] as const) {
  test(`refresh keeps its keyboard focus and rejects repeat activation at ${width}px in ${colorScheme}`, async ({ page }) => {
    await page.setViewportSize({ width, height: 830 });
    await page.emulateMedia({ colorScheme });
    const { links, refresh, more, offsets, release } = await setupPages(page, 'refresh');
    try {
      await refresh.press('Enter');
      await expect.poll(() => offsets).toEqual([0, 0]);
      await expect(refresh).toBeFocused();
      await expect(refresh).toHaveAttribute('aria-disabled', 'true');
      await page.keyboard.press('Enter');
      await page.keyboard.press('Space');
      // Both controls share the current read; activating the other one must
      // not start an overlapping page request.
      await more.press('Enter');
      await expect(more).toHaveAttribute('aria-disabled', 'true');
      await refresh.focus();
      await expect(links).toHaveText([title, secondTitle]);
    } finally {
      release();
    }
    await expect(links).toHaveText([older.title, title, secondTitle]);
    await expect(refresh).toBeEnabled();
    await expect(refresh).toBeFocused();
    await page.keyboard.press('Tab');
    await expect(links.first()).toBeFocused();
    expect(offsets).toEqual([0, 0]);
  });

  test(`older pagination preserves rows and takes focus to newly loaded items at ${width}px in ${colorScheme}`, async ({ page }) => {
    await page.setViewportSize({ width, height: 830 });
    await page.emulateMedia({ colorScheme });
    const { links, refresh, more, offsets, release } = await setupPages(page, 'older');
    try {
      await more.press('Enter');
      await expect.poll(() => offsets).toEqual([0, 25]);
      await expect(more).toBeFocused();
      await expect(more).toHaveAttribute('aria-disabled', 'true');
      await page.keyboard.press('Space');
      await refresh.press('Enter');
      await expect(refresh).toHaveAttribute('aria-disabled', 'true');
      await more.focus();
      await expect(links).toHaveText([title, secondTitle]);
    } finally {
      release();
    }
    await expect(links).toHaveText([title, secondTitle, older.title]);
    await expect(links.nth(2)).toBeFocused();
    await expect(more).toBeEnabled();
    await more.press('Enter');
    await expect(links).toHaveText([title, secondTitle, older.title, oldest.title]);
    await expect(links.nth(3)).toBeFocused();
    await expect(more).toHaveCount(0);
    expect(offsets).toEqual([0, 25, 50]);
  });
}

test('older page completion does not take focus back after the reader moved', async ({ page }) => {
  const { links, more, offsets, release } = await setupPages(page, 'older');
  const secondTitleLink = links.nth(1);
  try {
    await more.press('Enter');
    await expect.poll(() => offsets).toEqual([0, 25]);
    await secondTitleLink.focus();
  } finally {
    release();
  }
  await expect(links).toHaveText([title, secondTitle, older.title]);
  await expect(secondTitleLink).toBeFocused();
});

test('failed pagination leaves rows and focus intact and allows a keyboard retry', async ({ page }) => {
  const { links, more, offsets, release } = await setupPages(page, 'older', 'error');
  try {
    await more.press('Enter');
    await expect.poll(() => offsets).toEqual([0, 25]);
  } finally {
    release();
  }
  await expect(page.getByRole('status')).toHaveText('Unable to load notifications.');
  await expect(links).toHaveText([title, secondTitle]);
  await expect(more).toBeFocused();
  await page.keyboard.press('Enter');
  await expect(links).toHaveText([title, secondTitle, older.title]);
  await expect(links.nth(2)).toBeFocused();
  expect(offsets).toEqual([0, 25, 25]);
});

test('terminal older page with no unique rows retains the reader at the last item', async ({ page }) => {
  const { links, more, offsets, release } = await setupPages(page, 'older', 'empty');
  try {
    await more.press('Enter');
    await expect.poll(() => offsets).toEqual([0, 25]);
  } finally {
    release();
  }
  await expect(more).toHaveCount(0);
  await expect(links).toHaveText([title, secondTitle]);
  await expect(links.last()).toBeFocused();
});

for (const width of [320, 1440]) {
  test(`refresh cannot undo a confirmed mark as read at ${width}px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 830 });
    const { links, refresh, release, offsets } = await setupPages(page, 'refresh');
    const row = page.getByRole('listitem').filter({ hasText: title });
    const mark = row.getByRole('button', { name: /Mark.*as read/ });
    const read = row.getByText('Read', { exact: true });
    await page.route(`**${endpoint}/issue_opened/*/read`, (route) => {
      expect(route.request().method()).toBe('PUT');
      return route.fulfill({ status: 204 });
    });
    try {
      await refresh.click();
      await expect.poll(() => offsets).toEqual([0, 0]);
      await mark.click();
      await expect(read).toBeVisible();
    } finally {
      // The refresh snapshot still says unread, but includes a new notification.
      release();
    }
    await expect(links).toHaveText([older.title, title, secondTitle]);
    await expect(read).toBeVisible();
    await expect(mark).toHaveCount(0);
    await expect(page.getByRole('button', { name: `Mark “${older.title}” as read` })).toBeVisible();
  });
}

for (const fails of [false, true]) {
  test(`refresh replaces stale mark guidance on ${fails ? 'failure and retry' : 'success'}`, async ({ page }) => {
    const { mark, finish } = await setupInbox(page);
    finish(500);
    await mark.press('Enter');
    const status = page.getByRole('status');
    await expect(status).toHaveText(/Could not mark this notification as read/);
    const refresh = page.getByRole('button', { name: 'Refresh', exact: true });
    if (fails) {
      await page.route(`**${endpoint}?offset=0`, (route) =>
        route.fulfill({ status: 503, json: { error: 'Unable to load notifications' } }), { times: 1 });
      await refresh.press('Enter');
      await expect(status).toHaveText('Unable to load notifications.');
      await expect(refresh).toBeFocused();
      await expect(mark).toBeEnabled();
    }
    await refresh.press('Enter');
    await expect(status).toHaveCount(0);
    await expect(refresh).toBeFocused();
    await expect(mark).toBeEnabled();
  });
}

test('a mark failure during refresh still shows the error and leaves the item unread', async ({ page }) => {
  const { links, refresh, offsets, release } = await setupPages(page, 'refresh');
  const mark = page.getByRole('button', { name: `Mark “${title}” as read` });
  const error = page.getByText('Could not mark this notification as read.', { exact: false });
  await page.route(`**${endpoint}/issue_opened/*/read`, (route) =>
    route.fulfill({ status: 500, json: { error: 'Unable to record a read notification' } }));
  try {
    await refresh.press('Enter');
    await expect.poll(() => offsets).toEqual([0, 0]);
    await mark.press('Enter');
    await expect(error).toBeVisible();
  } finally {
    release();
  }
  await expect(links).toHaveText([older.title, title, secondTitle]);
  await expect(error).toBeVisible();
  await expect(mark).toBeEnabled();
  await expect(mark).toBeFocused();
});
