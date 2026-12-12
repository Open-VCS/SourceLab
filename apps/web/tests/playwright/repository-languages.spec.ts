import { expect, test } from '@playwright/test';

const id = '00000000-0000-4000-8000-000000000042';
const main = '1'.repeat(64);
const other = '2'.repeat(64);
const path = '/river/renderer';

test('production surface always shows Languages and measures the verified tree revision', async ({
  page,
}) => {
  test.setTimeout(30_000);
  await page.route('**/api/v1/auth/me', (route) =>
    route.fulfill({ status: 401, json: {} }),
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
  await page.route(`**/api/v1/repos/by-path${path}`, (route) =>
    route.fulfill({
      json: {
        id,
        project_id: '00000000-0000-4000-8000-000000000043',
        owner: 'river',
        slug: 'renderer',
        description: '',
        visibility: 'public',
        archived: false,
        issues_enabled: true,
        pulls_enabled: true,
        provisioning_state: 'active',
        lore_remote_url: null,
        lore_remote_name: 'river/renderer',
        created_at: '2026-12-01T00:00:00Z',
      },
    }),
  );
  await page.route(`**/api/v1/repos/${id}/permissions`, (route) =>
    route.fulfill({
      json: {
        can_view: true,
        can_write: false,
        can_admin: false,
        can_create_issue: false,
        archived: false,
        issues_enabled: true,
        pulls_enabled: true,
      },
    }),
  );
  await page.route(`**/api/v1/repos/${id}/open-counts`, (route) =>
    route.fulfill({ json: { open_issues: 0, open_pull_requests: 0 } }),
  );
  await page.route(`**/api/v1/repos/${id}/history*`, (route) =>
    route.fulfill({ json: { entries: [], has_more: false, total: 0 } }),
  );
  await page.route(`**/api/v1/repos/${id}/readme*`, (route) =>
    route.fulfill({ status: 404, json: { error: 'No README' } }),
  );
  await page.route(`**/api/v1/repos/${id}/star`, (route) =>
    route.fulfill({ json: { count: 0, starred: false } }),
  );
  await page.route(`**/api/v1/repos/${id}/branches`, (route) =>
    route.fulfill({
      json: {
        branches: [{ id: '3'.repeat(32), name: 'frontend', revision: other }],
      },
    }),
  );
  let finishTree = () => {};
  const treeReady = new Promise<void>((resolve) => {
    finishTree = resolve;
  });
  await page.route(`**/api/v1/repos/${id}/tree*`, async (route) => {
    await treeReady;
    const revision = new URL(route.request().url()).searchParams.get(
      'revision',
    );
    return route.fulfill({
      json: {
        entries: [{ path: 'source.go', kind: 'file' }],
        revision: revision ?? 'HEAD',
        verified_revision: revision ?? main,
      },
    });
  });

  const requests: string[] = [];
  let failOther = true;
  await page.route(`**/api/v1/repos/${id}/languages*`, (route) => {
    const revision =
      new URL(route.request().url()).searchParams.get('revision') ?? '';
    requests.push(revision);
    if (revision === other && failOther) {
      failOther = false;
      return route.fulfill({ status: 503, json: { error: 'busy' } });
    }
    return route.fulfill({
      json:
        revision === main
          ? {
              revision,
              bytes: 100,
              groups: [
                { name: 'Go', bytes: 80 },
                { name: 'CSS', bytes: 20 },
              ],
            }
          : { revision, bytes: 0, groups: [] },
    });
  });

  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto(path);
  await expect(
    page.getByRole('heading', { level: 1, name: 'renderer' }),
  ).toBeVisible({ timeout: 15_000 });
  const card = page.getByRole('region', { name: 'Languages' });
  await expect(card).toBeHidden();
  expect(requests).toEqual([]);
  finishTree();
  await expect(page.getByText('source.go', { exact: true })).toBeVisible();
  await expect(card.getByRole('heading', { name: 'Languages' })).toBeVisible();
  await expect(card.locator('details, summary')).toHaveCount(0);
  const legend = card.getByRole('list', {
    name: 'Share of recognised source bytes',
  });
  await expect(legend.getByRole('listitem')).toHaveText(['Go 80%', 'CSS 20%']);
  expect(requests).toEqual([main]);
  for (const width of [1440, 390, 320]) {
    await page.setViewportSize({ width, height: 900 });
    await expect(legend).toBeVisible();
    expect(
      await page.evaluate(
        () => document.documentElement.scrollWidth <= window.innerWidth,
      ),
    ).toBe(true);
  }

  await page.goto(`${path}?revision=${other}`);
  await expect(card.getByRole('status')).toHaveText(
    'Language breakdown is unavailable.',
  );
  await card.getByRole('button', { name: 'Try again' }).click();
  await expect(card.getByRole('status')).toHaveText(
    'No recognised source files at this revision.',
  );
  expect(requests).toEqual([main, other, other]);
});
