import { expect, type Page, test } from '@playwright/test';
import type { WorkDirectoryEntry } from '../../src/lib/api/work';

const repositoryId = '00000000-0000-4000-8000-000000000042';
const initialMilestoneId = '00000000-0000-4000-8000-000000000043';
const createdMilestoneId = '00000000-0000-4000-8000-000000000045';
const path = '/dashboard/directory?view=milestones';
const initial: WorkDirectoryEntry = {
  id: initialMilestoneId,
  title: 'Vertical slice',
  description: 'Implementation, tests and documentation.',
  context: 'river/versionlab',
  state: 'open',
  repository_id: repositoryId,
  due_date: '2026-12-01',
  issues_total: 4,
  issues_closed: 3,
  can_manage: true,
  href: `/river/versionlab/issues?milestone=${initialMilestoneId}`,
};

async function workspace(page: Page, mutable = true): Promise<void> {
  await page.clock.setFixedTime(new Date('2026-12-07T16:00:00Z'));
  let items = [
    { ...initial, can_manage: mutable },
    {
      ...initial,
      id: 'closed-row',
      title: 'Demo',
      state: 'closed',
      can_manage: mutable,
      due_date: '',
      issues_closed: 4,
    },
    {
      ...initial,
      id: 'readonly-row',
      title: 'Reference release',
      state: 'open',
      can_manage: false,
      due_date: '2027-01-16',
      issues_total: 0,
      issues_closed: 0,
    },
  ];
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
        name: 'VersionLab',
        allow_public_registration: true,
        default_repository_visibility: 'private',
      },
    }),
  );
  await page.route('**/api/v1/user/work/items?*', (route) =>
    route.fulfill({
      json: {
        items: [],
        next_offset: null,
        counts: {},
      },
    }),
  );
  await page.route('**/api/v1/user/work/todos?*', (route) =>
    route.fulfill({
      json: {
        items: [],
        next_offset: null,
        total: 0,
      },
    }),
  );
  await page.route('**/api/v1/user/work/directory?*', (route) => {
    const query = new URL(route.request().url()).searchParams;
    if (query.get('view') === 'milestone_repositories')
      return route.fulfill({
        json: {
          items: mutable
            ? [
                {
                  id: repositoryId,
                  repository_id: repositoryId,
                  title: 'versionlab',
                  description: '',
                  context: 'river/versionlab',
                  state: 'public',
                  href: '/river/versionlab',
                },
              ]
            : [],
          next_offset: null,
        },
      });
    const matching = items.filter((row) =>
      row.title.toLowerCase().includes(query.get('q')?.toLowerCase() ?? ''),
    );
    const state = query.get('state');
    return route.fulfill({
      json: {
        items: matching.filter((row) => state === 'all' || row.state === state),
        next_offset: null,
        counts: {
          open: matching.filter((row) => row.state === 'open').length,
          closed: matching.filter((row) => row.state === 'closed').length,
          all: matching.length,
        },
      },
    });
  });
  const mutations = `**/api/v1/repos/${repositoryId}/milestones`;
  await page.route(mutations, (route) => {
    const draft = route.request().postDataJSON();
    const row = {
      ...initial,
      ...draft,
      id: createdMilestoneId,
      href: `/river/versionlab/issues?milestone=${createdMilestoneId}`,
      issues_closed: 0,
      issues_total: 0,
    };
    items = [...items, row];
    return route.fulfill({
      status: 201,
      json: { ...row, created_at: '2026-12-07T16:00:00Z', closed_at: null },
    });
  });
  await page.route(`${mutations}/*`, (route) => {
    const id = new URL(route.request().url()).pathname.split('/').at(-1);
    const draft = route.request().postDataJSON();
    items = items.map((row) => (row.id === id ? { ...row, ...draft } : row));
    const row = items.find((item) => item.id === id);
    if (!row)
      return route.fulfill({ status: 404, json: { error: 'Not found' } });
    return route.fulfill({
      json: {
        ...row,
        created_at: '2026-12-01T16:00:00Z',
        closed_at: row.state === 'closed' ? '2026-12-07T16:00:00Z' : null,
      },
    });
  });
}

for (const [colorScheme, width] of [
  ['dark', 1440],
  ['light', 390],
] as const) {
  test(`production surface renders real milestone states and links at ${width}px in ${colorScheme}`, async ({
    page,
  }) => {
    await page.setViewportSize({ width, height: 900 });
    await page.emulateMedia({ colorScheme });
    await workspace(page);
    await page.goto(path);
    const heading = page.getByRole('heading', { name: 'Milestones' });
    await expect(heading).toBeVisible();
    await expect(
      page.getByRole('button', { name: 'Open 2', exact: true }),
    ).toHaveAttribute('aria-pressed', 'true');
    await expect(
      page.getByRole('link', { name: initial.title }),
    ).toHaveAttribute('href', initial.href);
    await expect(
      page.getByRole('progressbar', {
        name: 'Issue completion for Vertical slice',
      }),
    ).toHaveAttribute('value', '75');
    await expect(page.getByText('Expired', { exact: true })).toBeVisible();
    await expect(page.getByLabel('Actions for Reference release')).toHaveCount(
      0,
    );
    expect(
      await page.evaluate(() => document.documentElement.scrollWidth),
    ).toBe(width);
    const output = process.env.VERSIONLAB_MILESTONES_CAPTURE;
    if (output)
      await page.screenshot({
        path: `${output}/milestones-${colorScheme}-${width}.png`,
        animations: 'disabled',
      });
    await page.getByRole('button', { name: 'Closed 1', exact: true }).click();
    await expect(page.getByRole('link', { name: 'Demo' })).toBeVisible();
    await expect(page.getByRole('link', { name: initial.title })).toHaveCount(
      0,
    );
    await page.getByRole('button', { name: 'All 3', exact: true }).click();
    await page.getByLabel('Filter by milestone name').fill('reference');
    await expect(
      page.getByRole('link', { name: 'Reference release' }),
    ).toBeVisible();
    await expect(page.getByRole('link', { name: 'Demo' })).toHaveCount(0);
    await expect(
      page.getByRole('button', { name: 'All 1', exact: true }),
    ).toBeVisible();
  });
}

test('production surface creates, edits, closes, and reopens a milestone through repository APIs', async ({
  page,
}) => {
  await workspace(page);
  await page.goto(path);
  await page
    .getByLabel('Repository to create milestone')
    .selectOption(repositoryId);
  await page.getByRole('button', { name: 'New milestone' }).click();
  const create = page.getByRole('dialog', { name: 'Create milestone' });
  await create.getByLabel('Title').fill('Release candidate');
  await create.getByLabel('Description').fill('Package the change.');
  await create.getByLabel('Due date').fill('2027-01-04');
  await create.getByRole('button', { name: 'Create milestone' }).click();
  await expect(page.getByText('Milestone created.')).toBeVisible();
  await expect(
    page.getByRole('link', { name: 'Release candidate' }),
  ).toBeVisible();

  await page.getByLabel('Actions for Release candidate').click();
  await page.getByRole('button', { name: 'Edit milestone' }).click();
  const edit = page.getByRole('dialog', { name: 'Edit milestone' });
  await expect(edit.getByLabel('Description')).toHaveValue(
    'Package the change.',
  );
  await edit.getByLabel('Title').fill('Release bundle');
  await edit.getByRole('button', { name: 'Save changes' }).click();
  await expect(
    page.getByRole('link', { name: 'Release bundle' }),
  ).toBeVisible();

  await page.getByLabel('Actions for Release bundle').click();
  await page
    .getByRole('button', { name: 'Close milestone', exact: true })
    .click();
  await expect(page.getByText('Milestone closed.')).toBeVisible();
  await expect(page.getByRole('link', { name: 'Release bundle' })).toHaveCount(
    0,
  );
  await page.getByRole('button', { name: 'Closed 2', exact: true }).click();
  await page.getByLabel('Actions for Release bundle').click();
  await page.getByRole('button', { name: 'Reopen milestone' }).click();
  await expect(page.getByText('Milestone reopened.')).toBeVisible();
  await expect(page.getByRole('link', { name: 'Release bundle' })).toHaveCount(
    0,
  );
  await page.getByRole('button', { name: 'Open 3', exact: true }).click();
  await expect(
    page.getByRole('link', { name: 'Release bundle' }),
  ).toBeVisible();
});

test('production surface hides milestone management without repository permission', async ({
  page,
}) => {
  await workspace(page, false);
  await page.goto(path);
  await expect(page.getByRole('link', { name: initial.title })).toBeVisible();
  await expect(page.getByRole('button', { name: 'New milestone' })).toHaveCount(
    0,
  );
  await expect(page.getByLabel('Actions for Vertical slice')).toHaveCount(0);
});
