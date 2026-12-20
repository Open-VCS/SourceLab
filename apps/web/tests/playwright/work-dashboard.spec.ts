import { expect, type Page, test } from './fixture';

const repoId = '00000000-0000-4000-8000-000000000061';
const timestamp = '2026-12-06T13:35:00Z';
const repo = {
  id: repoId,
  kind: 'repository',
  title: 'river/sourcelab',
  repository: 'river/sourcelab',
  occurred_at: timestamp,
  href: '/river/sourcelab',
  repository_id: repoId,
  starred: false,
};
const issue = {
  id: '00000000-0000-4000-8000-000000000063',
  kind: 'issue',
  title: 'Document native Lore authentication',
  repository: 'river/sourcelab',
  occurred_at: timestamp,
  href: '/river/sourcelab/issues/00000000-0000-4000-8000-000000000063',
  state: 'open',
};
const pull = {
  id: '00000000-0000-4000-8000-000000000064',
  kind: 'pull',
  title: 'Improve the repository activity feed',
  repository: 'river/sourcelab',
  occurred_at: timestamp,
  href: '/dashboard/pulls/00000000-0000-4000-8000-000000000064',
  state: 'open',
};
const counts = {
  attention: 2,
  assigned_issues: 1,
  all_issues: 1,
  created_pulls: 0,
  all_pulls: 1,
  assigned_pulls: 1,
  review_requested: 1,
};

async function workspace(page: Page): Promise<void> {
  let starred = false;
  let todo = false;
  await page.clock.setFixedTime(new Date('2026-12-07T10:00:00Z'));
  await page.route('**/api/v1/auth/me', (route) =>
    route.fulfill({
      json: {
        user: {
          id: '00000000-0000-4000-8000-000000000001',
          username: 'river',
          email: 'river@source.example.test',
        },
      },
    }),
  );
  await page.route('**/api/v1/instance', (route) =>
    route.fulfill({
      json: {
        name: 'SourceLab',
        allow_public_registration: true,
        default_repository_visibility: 'private',
      },
    }),
  );
  await page.route('**/api/v1/user/work/items?*', (route) => {
    const filter = new URL(route.request().url()).searchParams.get('filter');
    const items =
      filter === 'attention'
        ? [issue, pull]
        : filter === 'assigned_issues' || filter === 'all_issues'
          ? [issue]
          : filter === 'created_pulls'
            ? []
            : [pull];
    return route.fulfill({ json: { items, counts, next_offset: null } });
  });
  await page.route('**/api/v1/user/work/activity?*', (route) => {
    const query = new URL(route.request().url()).searchParams;
    const personal = query.get('scope') === 'mine';
    const first = query.get('offset') === '0';
    const title = first
      ? personal
        ? 'Document native Lore authentication'
        : 'Review repository permissions'
      : 'Add an architecture note';
    return route.fulfill({
      json: {
        items: [
          {
            ...issue,
            id: first ? issue.id : 'next-activity',
            title,
            kind: first ? 'issue_opened' : 'issue_commented',
            actor: personal ? 'river' : 'fern',
          },
        ],
        next_offset: first ? 20 : null,
      },
    });
  });
  await page.route('**/api/v1/user/work/access?*', (route) => {
    const filter = new URL(route.request().url()).searchParams.get('filter');
    const items =
      filter === 'recent'
        ? [{ ...issue, repository_id: repoId, starred }]
        : filter === 'starred' && !starred
          ? []
          : [{ ...repo, starred }];
    return route.fulfill({ json: { items, next_offset: null } });
  });
  await page.route('**/api/v1/user/work/stars/*', (route) => {
    starred = route.request().method() === 'PUT';
    return route.fulfill({ json: { starred } });
  });
  await page.route('**/api/v1/user/work/todos**', (route) => {
    if (route.request().method() !== 'GET') {
      todo = route.request().method() === 'POST';
      return route.fulfill({ json: { open: todo } });
    }
    return route.fulfill({
      json: {
        items: todo ? [{ ...issue, repository_id: repoId, starred }] : [],
        next_offset: null,
        total: todo ? 1 : 0,
      },
    });
  });
  await page.route('**/api/v1/user/work/directory?*', (route) =>
    route.fulfill({
      json: { items: [], next_offset: null },
    }),
  );
}

for (const [colorScheme, width, height] of [
  ['dark', 1440, 900],
  ['light', 1440, 900],
  ['dark', 390, 900],
  ['light', 390, 900],
  ['dark', 5120, 1440],
] as const) {
  test(`production surface lays out Your work in ${colorScheme} at ${width}px`, async ({
    page,
  }) => {
    await page.setViewportSize({ width, height });
    await page.emulateMedia({ colorScheme });
    await workspace(page);
    await page.goto('/dashboard');
    const attention = page.getByRole('region', {
      name: 'Items that need your attention',
    });
    const pulls = page.getByRole('region', { name: 'Pull requests' });
    const quick = page.getByRole('region', { name: 'Quick access' });
    await expect(
      attention.getByRole('link', { name: issue.title }),
    ).toHaveAttribute('href', issue.href);
    await expect(pulls.getByRole('link', { name: pull.title })).toHaveAttribute(
      'href',
      pull.href,
    );
    await expect(quick.getByRole('link', { name: issue.title })).toBeVisible();
    await expect(
      page.getByRole('heading', { name: 'Latest updates' }),
    ).toBeVisible();
    expect(
      await page.evaluate(() => document.documentElement.scrollWidth),
    ).toBe(width);
    const primary = await attention.boundingBox();
    const secondary = await pulls.boundingBox();
    if (!primary || !secondary)
      throw new Error('Expected both dashboard columns');
    if (width < 500) expect(secondary.y).toBeGreaterThan(primary.y);
    else {
      expect(secondary.y).toBe(primary.y);
      expect(primary.width / secondary.width).toBeGreaterThan(1.5);
    }
    const screenshotDir = process.env.SOURCELAB_DASHBOARD_CAPTURE;
    if (screenshotDir)
      await page.screenshot({
        path: `${screenshotDir}/dashboard-${colorScheme}-${width}.png`,
        fullPage: true,
        animations: 'disabled',
      });
  });
}

test('production surface applies dashboard filters, paginates activity, and retries a failed section', async ({
  page,
}) => {
  await workspace(page);
  let fail = true;
  await page.route('**/api/v1/user/work/activity?*', async (route) => {
    if (!fail) return route.fallback();
    fail = false;
    await route.fulfill({
      status: 500,
      json: { error: 'Activity unavailable' },
    });
  });
  await page.goto('/dashboard');
  const activity = page.getByRole('region', { name: 'Latest updates' });
  await expect(activity.getByRole('alert')).toContainText(
    'Could not load latest updates.',
  );
  await activity.getByRole('button', { name: 'Retry' }).click();
  await expect(activity.getByRole('link', { name: issue.title })).toBeVisible();
  await activity
    .getByRole('combobox', { name: 'Activity scope' })
    .selectOption('repositories');
  await expect(page).toHaveURL(/scope=repositories/);
  await expect(
    activity.getByRole('link', { name: 'Review repository permissions' }),
  ).toBeVisible();
  await activity.getByRole('button', { name: 'Load more' }).click();
  await expect(
    activity.getByRole('link', { name: 'Add an architecture note' }),
  ).toBeVisible();
  await expect(
    activity.getByRole('link', { name: 'Review repository permissions' }),
  ).toBeVisible();

  const attention = page.getByRole('region', {
    name: 'Items that need your attention',
  });
  await attention.getByRole('link', { name: 'Review requested 1' }).click();
  await expect(attention.getByRole('link', { name: issue.title })).toHaveCount(
    0,
  );
  await expect(attention.getByRole('link', { name: pull.title })).toBeVisible();
  const pulls = page.getByRole('region', { name: 'Pull requests' });
  await pulls.getByRole('link', { name: 'Created by you 0' }).click();
  await expect(
    pulls.getByText('You have not created any pull requests yet.'),
  ).toBeVisible();
});

for (const width of [320, 390, 1440]) {
  test(`Your work filters retain keyboard focus, counts and history at ${width}px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 720 });
    await workspace(page);
    await page.goto('/dashboard?view=pulls');
    const filters = page.getByRole('navigation', { name: 'Pull request filters' });
    const review = filters.getByRole('link', { name: 'Review requested 1' });
    const created = filters.getByRole('link', { name: 'Created by you 0' });
    const title = page.getByRole('link', { name: pull.title, exact: true });
    await review.press('Enter');
    await expect(page).toHaveURL(/view=pulls&pulls=review_requested$/);
    await expect(review).toHaveAttribute('aria-current', 'true');
    await expect(review).toBeFocused();
    await page.keyboard.press('Tab');
    await expect(created).toBeFocused();
    await expect(title).toHaveAttribute('href', pull.href);
    for (const colorScheme of ['light', 'dark'] as const) {
      await page.emulateMedia({ colorScheme });
      expect(await title.evaluate((link) => link.getBoundingClientRect().height)).toBeGreaterThanOrEqual(width < 640 ? 44 : 32);
      expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
    }
    await page.keyboard.press('Enter');
    await expect(page.getByText('You have not created any pull requests yet.')).toBeVisible();
    await expect(created).toBeFocused();
    await page.goBack();
    await expect(review).toHaveAttribute('aria-current', 'true');
    await expect(title).toBeVisible();
    await page.reload();
    await expect(review).toHaveAttribute('aria-current', 'true');
  });
}

test('production surface retains starred work, to-dos, and a collapsed sidebar across dashboard views', async ({
  page,
}) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await workspace(page);
  await page.goto('/dashboard');
  const attention = page.getByRole('region', {
    name: 'Items that need your attention',
  });
  await attention
    .getByRole('button', { name: `Add to to-do list: ${issue.title}` })
    .click();
  const nav = page.getByRole('navigation', { name: 'Your work', exact: true });
  await nav.getByRole('link', { name: 'To-do list 1' }).click();
  await expect(nav.getByRole('link', { name: 'To-do list 1' })).toHaveAttribute(
    'aria-current',
    'page',
  );
  await page.getByRole('button', { name: `Mark done: ${issue.title}` }).click();
  await expect(page.getByText('Your to-do list is clear.')).toBeVisible();

  await page.getByRole('button', { name: 'Collapse sidebar' }).click();
  await nav.getByRole('link', { name: 'Repositories', exact: true }).click();
  await page.getByRole('button', { name: `Star ${repo.title}` }).click();
  await expect(
    page.getByRole('button', { name: `Unstar ${repo.title}` }),
  ).toBeVisible();
  await page.getByRole('link', { name: 'Starred', exact: true }).click();
  await page.reload();
  await expect(
    page.getByRole('button', { name: 'Expand sidebar' }),
  ).toBeVisible();
  await expect(page.getByRole('link', { name: repo.title })).toBeVisible();

  await nav.getByRole('link', { name: 'Milestones' }).click();
  await expect(nav.getByRole('link', { name: 'Milestones' })).toHaveAttribute(
    'aria-current',
    'page',
  );
  await expect(page.getByRole('heading', { name: 'Milestones' })).toBeVisible();
});

test('production surface expands the mobile work navigation only when requested', async ({
  page,
}) => {
  await page.setViewportSize({ width: 320, height: 780 });
  await workspace(page);
  await page.goto('/dashboard');
  const toggle = page.getByRole('button', { name: 'Your work' });
  await expect(toggle).toHaveAttribute('aria-expanded', 'false');
  await toggle.click();
  const navigation = page.getByRole('navigation', {
    name: 'Your work',
    exact: true,
  });
  await expect(navigation).toBeVisible();
  await navigation.getByRole('link', { name: 'Activity' }).click();
  await expect(toggle).toHaveAttribute('aria-expanded', 'false');
  await expect(
    page.getByRole('heading', { name: 'Activity', exact: true }),
  ).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(
    320,
  );
});

test('production surface redirects anonymous dashboard visits without requesting private work', async ({
  page,
}) => {
  let requestedWork = false;
  await page.route('**/api/v1/auth/me', (route) =>
    route.fulfill({ status: 401, json: { error: 'authentication required' } }),
  );
  await page.route('**/api/v1/user/work/**', (route) => {
    requestedWork = true;
    return route.fulfill({
      status: 401,
      json: { error: 'authentication required' },
    });
  });
  await page.goto('/dashboard?view=issues');
  await expect(page).toHaveURL(/\/sign-in$/);
  expect(requestedWork).toBe(false);
});

test('production surface filters the dedicated activity timeline by audience and event type', async ({ page }) => {
  await workspace(page);
  await page.route('**/api/v1/user/work/activity?*', (route) => {
    const params = new URL(route.request().url()).searchParams;
    const comments = params.get('kind') === 'comments';
    const starred = params.get('scope') === 'starred';
    return route.fulfill({ json: {
      items: [{
        ...issue,
        id: 'matching-event',
        kind: comments ? 'issue_commented' : 'issue_opened',
        title: starred && comments ? 'Comment in a starred repository' : 'Visible issue activity',
        actor: 'fern',
      }],
      next_offset: null,
    } });
  });
  await page.goto('/dashboard?view=activity');
  await expect(page.getByRole('heading', { name: 'Activity', exact: true })).toBeVisible();
  const scopes = page.getByRole('navigation', { name: 'Activity scope' });
  const kinds = page.getByRole('navigation', { name: 'Event type' });
  await scopes.getByRole('link', { name: 'Starred repositories' }).click();
  await kinds.getByRole('link', { name: 'Comments' }).click();
  await expect(page.getByRole('link', { name: 'Comment in a starred repository' })).toHaveAttribute('href', issue.href);
  await expect(scopes.getByRole('link', { name: 'Starred repositories' })).toHaveAttribute('aria-current', 'true');
  await expect(kinds.getByRole('link', { name: 'Comments' })).toHaveAttribute('aria-current', 'true');
});

test('production surface expands signed-in chrome to the wide viewport gutters', async ({ page }) => {
  await page.setViewportSize({ width: 2048, height: 1020 });
  await workspace(page);
  await page.goto('/dashboard');
  await expect(page.getByRole('heading', { name: 'river' })).toBeVisible();
  const measure = await page.evaluate(() => {
    const header = document.querySelector('.app-header__inner')?.getBoundingClientRect();
    const footer = document.querySelector('.app-footer')?.getBoundingClientRect();
    return [header?.left, header?.right, footer?.left, footer?.right, document.documentElement.clientWidth];
  });
  expect(measure[0]).toBeLessThan(48);
  expect(measure[0]).toBe(measure[2]);
  expect(measure[1]).toBe(measure[3]);
  expect((measure[4] ?? 0) - (measure[1] ?? 0)).toBeLessThan(48);
});
