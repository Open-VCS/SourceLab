import { expect, type BrowserContext, type Locator, type Page, test } from './fixture';

const path = '/river/renderer';
const repo = '00000000-0000-4000-8000-000000000040';
const project = '00000000-0000-4000-8000-000000000041';
const user = { id: '00000000-0000-4000-8000-000000000042', username: 'river', email: 'river@example.test' };
const now = '2026-12-01T00:00:00Z';
const api = `**/api/v1/repos/${repo}`;
const pull = {
  id: '00000000-0000-4000-8000-000000000064', title: 'Update rendering tests', state: 'closed', draft: false,
  href: '/dashboard/pulls/00000000-0000-4000-8000-000000000064', updated_at: now, source_branch: 'feature', target_branch: 'main',
};
const nextPull = { ...pull, id: '00000000-0000-4000-8000-000000000065', title: 'Improve shader warnings', state: 'merged' };
const issue = {
  id: '00000000-0000-4000-8000-000000000066', repository_id: repo, title: 'Review scene inspector', body: 'Inspect renderer',
  state: 'closed', author_id: user.id, author_username: user.username, created_at: now, updated_at: now, closed_at: now,
  assignees: [user], labels: [], milestone: null,
};
const nextIssue = { ...issue, id: '00000000-0000-4000-8000-000000000067', title: 'Review material inspector' };

async function mockItems(context: BrowserContext) {
  const work = `**/api/v1/user/work/pulls/${pull.id}`;
  await context.route('**/api/v1/auth/me', route => route.fulfill({ json: { user } }));
  await context.route(`**/api/v1/repos/by-path${path}`, route => route.fulfill({ json: {
    id: repo, project_id: project, owner: 'river', slug: 'renderer', description: '',
    visibility: 'public', archived: false, issues_enabled: true, pulls_enabled: true,
    provisioning_state: 'active', lore_remote_name: 'river/renderer', lore_remote_url: null, created_at: now,
  } }));
  await context.route(`${api}/permissions`, route => route.fulfill({ json: {
    can_view: true, can_write: false, can_admin: false, can_create_issue: false, archived: false, issues_enabled: true, pulls_enabled: true,
  } }));
  await context.route(`${api}/pulls?*`, route => route.fulfill({ json: { items: [pull, nextPull], total: 2, page: 1, per_page: 20, total_pages: 1 } }));
  await context.route(work, route => route.fulfill({ json: {
    ...pull, kind: 'pull', description: 'PR details', repository: 'river/renderer', repository_id: repo, repository_href: path,
    occurred_at: now, can_manage_people: false, assignees: [], reviewers: [], base_revision: 'a'.repeat(64), head_revision: 'b'.repeat(64),
  } }));
  await context.route(`${work}/discussion?*`, route => route.fulfill({ json: {
    can_comment: false, can_review: false, items: [], next_offset: null, summary: { approved: 0, changes_requested: 0 },
  } }));
  await context.route('**/api/v1/user/work/todos/status?*', route => route.fulfill({ json: { saved: false } }));
  await context.route(`${api}/labels`, route => route.fulfill({ json: [] }));
  await context.route(`${api}/milestones`, route => route.fulfill({ json: [] }));
  await context.route(`${api}/issues?*`, route => route.fulfill({
    json: { items: [issue, nextIssue], total: 2, page: 1, per_page: 20, total_pages: 1 },
  }));
  await context.route(`${api}/issues/${issue.id}`, route => route.fulfill({ json: issue }));
  await context.route(`**/api/v1/issues/${issue.id}/comments?*`, route => route.fulfill({
    json: { items: [], total: 0, page: 1, per_page: 20, total_pages: 0 },
  }));
}

const cases = [
  { name: 'pull request', list: `${path}?view=pulls&state=closed`, url: `${path}/pulls/${pull.id}`, first: pull.title, next: nextPull.title,
    metadata: 'code', state: '.state' },
  { name: 'issue', list: `${path}/issues?state=closed`, url: `${path}/issues/${issue.id}`, first: issue.title, next: nextIssue.title,
    metadata: '.issue-row__meta', state: '.state-badge' },
] as const;

async function pointAt(target: Locator, blank = false) {
  await target.scrollIntoViewIfNeeded();
  const box = await target.boundingBox();
  if (!box) throw new Error('Missing element in repository row');
  return { x: box.x + box.width / 2, y: box.y + (blank ? box.height - 3 : box.height / 2) };
}

const matchup = ({ pathname, search }: URL, route: string) => `${pathname}${search}` === route;

async function expectDetail(page: Page, scenario: typeof cases[number]) {
  await expect(page).toHaveURL(url => matchup(url, scenario.url));
  await expect(page.getByRole('heading', { name: scenario.first, exact: true })).toBeVisible();
}

for (const width of [390, 1440]) {
  test.describe(`repository item links at ${width}px`, () => {
    test.use({ hasTouch: width === 390 });
    for (const scenario of cases) {
      test(`production surface: entire repository ${scenario.name} row opens at ${width}px`, async ({ page, context }) => {
        await page.setViewportSize({ width, height: 850 });
        await page.emulateMedia({ colorScheme: width === 390 ? 'dark' : 'light' });
        await mockItems(context);
        await page.goto(scenario.list);
        const row = page.getByRole('listitem').filter({ hasText: scenario.first });
        const link = row.getByRole('link', { name: scenario.first, exact: true });
        const next = page.getByRole('link', { name: scenario.next, exact: true });
        await expect(link).toHaveAttribute('href', scenario.url);
        for (const [target, blank] of [[row, true], [row.locator(scenario.metadata).first(), false],
          [row.locator(scenario.state), false], [link, false]] as const) {
          const point = await pointAt(target, blank);
          if (width === 390) await page.touchscreen.tap(point.x, point.y);
          else await page.mouse.click(point.x, point.y);
          await expectDetail(page, scenario);
          await page.goBack();
          await expect(page).toHaveURL(url => matchup(url, scenario.list));
          await expect(link).toBeVisible();
        }

        await expect(row.getByRole('link')).toHaveCount(1);
        await link.press('Tab');
        await expect(next).toBeFocused();
        await page.keyboard.press('Shift+Tab');
        await expect(link).toBeFocused();
        expect(await link.evaluate(a => getComputedStyle(a, '::after').outlineStyle)).toBe('solid');
        expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);

        if (width === 1440) {
          const point = await pointAt(row, true);
          const targetUrl = new URL(scenario.url, page.url()).href;
          // Verify that the browser opens a real tab and requests the exact link.
          // The ordinary clicks above already verify the fully rendered item.
          await context.route(targetUrl, route => route.fulfill({
            contentType: 'text/html', body: '<!doctype html><title>New tab target</title>',
          }));
          await page.keyboard.down('Control');
          try {
            const [opened, navigation] = await Promise.all([
              context.waitForEvent('page', { timeout: 8000 }),
              context.waitForEvent('request', { timeout: 8000, predicate: request => request.isNavigationRequest() && request.url() === targetUrl }),
              page.mouse.click(point.x, point.y),
            ]);
            expect(navigation.url()).toBe(targetUrl);
            await expect(page).toHaveURL(url => matchup(url, scenario.list));
            await opened.close();
          } finally {
            await page.keyboard.up('Control');
            await context.unroute(targetUrl);
          }
        }
        await link.press('Enter');
        await expectDetail(page, scenario);
      });
    }
  });
}

async function expectTerminalTone(badge: Locator, tone: 'green' | 'red') {
  const colors = await badge.evaluate(element => {
    const canvas = document.createElement('canvas');
    const painter = canvas.getContext('2d');
    if (!painter) throw new Error('Cannot read rendered badge colors');
    const rgb = (color: string) => {
      painter.clearRect(0, 0, 1, 1);
      painter.fillStyle = color;
      painter.fillRect(0, 0, 1, 1);
      const [red = 0, green = 0, blue = 0] = painter.getImageData(0, 0, 1, 1).data;
      return { red, green, blue };
    };
    const style = getComputedStyle(element);
    return { foreground: rgb(style.color), background: rgb(style.backgroundColor) };
  });
  for (const color of Object.values(colors)) {
    expect(color[tone]).toBeGreaterThan(color[tone === 'green' ? 'red' : 'green']);
    expect(color[tone]).toBeGreaterThan(color.blue);
  }
  const luminance = ({ red, green, blue }: typeof colors.foreground) => {
    const linear = (channel: number) => {
      const srgb = channel / 255;
      return srgb <= 0.04045 ? srgb / 12.92 : ((srgb + 0.055) / 1.055) ** 2.4;
    };
    return .2126 * linear(red) + .7152 * linear(green) + .0722 * linear(blue);
  };
  const levels = Object.values(colors).map(luminance);
  expect((Math.max(...levels) + .05) / (Math.min(...levels) + .05)).toBeGreaterThanOrEqual(4.5);
}

for (const colorScheme of ['light', 'dark'] as const) {
  test(`production surface: merged and closed row badges use distinct semantic tones in ${colorScheme}`, async ({ page, context }) => {
    await page.setViewportSize({ width: colorScheme === 'dark' ? 390 : 1440, height: 850 });
    await page.emulateMedia({ colorScheme });
    await mockItems(context);
    await page.goto(`${path}?view=pulls&state=closed`);
    const pulls = page.getByRole('navigation', { name: 'Pull request status' });
    const closedTab = pulls.getByRole('link', { name: 'Closed', exact: true });
    await expect(closedTab).toHaveAttribute('aria-current', 'page');
    const closed = page.getByRole('listitem').filter({ hasText: pull.title }).getByText('closed', { exact: true });
    const merged = page.getByRole('listitem').filter({ hasText: nextPull.title }).getByText('merged', { exact: true });
    await expect(closed).toBeVisible();
    await expect(merged).toBeVisible();
    await expectTerminalTone(closed, 'red');
    await expectTerminalTone(merged, 'green');
    expect(await closedTab.evaluate(tab => getComputedStyle(tab).color)).not.toBe(await closed.evaluate(badge => getComputedStyle(badge).color));

    await page.goto(`${path}/issues?state=closed`);
    const state = page.getByRole('listitem').filter({ hasText: issue.title }).locator('.state-badge');
    await expect(state).toBeVisible();
    await expect(state).toContainText('closed');
    await expectTerminalTone(state, 'red');
  });
}
