import { expect, test } from '@playwright/test';

const repo = '00000000-0000-4000-8000-000000000060';
const pull = '00000000-0000-4000-8000-000000000064';
const user = '00000000-0000-4000-8000-000000000062';
const earlier = 'a'.repeat(64);
const newer = 'b'.repeat(64);
const base = 'c'.repeat(64);

for (const [width, colorScheme] of [[390, 'dark'], [1440, 'light']] as const) {
  test(`production surface shows checks for the exact pull revision at ${width}px`, async ({ page, context, baseURL }) => {
    if (!baseURL) throw new Error('Preview URL required');
    await page.setViewportSize({ width, height: 900 });
    await page.emulateMedia({ colorScheme });
    await context.addCookies([{ name: 'versionlab_csrf', value: 'review-pins', url: baseURL }]);
    await page.route('**/api/v1/auth/me', (route) => route.fulfill({ json: {
      user: { id: user, username: 'fern', email: 'fern@example.test' },
    } }));
    await page.route('**/api/v1/instance', (route) => route.fulfill({ json: {
      name: 'VersionLab', default_repository_visibility: 'private', allow_public_registration: true,
    } }));
    await page.route('**/api/v1/user/work/items?*', (route) => route.fulfill({ json: { items: [], counts: {}, next_offset: null } }));
    await page.route('**/api/v1/user/work/todos?*', (route) => route.fulfill({ json: { items: [], total: 0, next_offset: null } }));
    await page.route('**/api/v1/user/work/recent', (route) => route.fulfill({ status: 204 }));
    await page.route('**/api/v1/user/work/todos/status?*', (route) => route.fulfill({ json: { saved: false } }));
    let revision = earlier;
    const path = `**/api/v1/user/work/pulls/${pull}`;
    await page.route(path, (route) => route.fulfill({ json: {
      id: pull, kind: 'pull', state: 'open', title: 'Review native results', description: '',
      repository: 'fern/check', repository_id: repo, repository_href: '/fern/check', href: `/dashboard/pulls/${pull}`,
      occurred_at: '2026-12-08T13:00:00Z', source_branch: 'feature', target_branch: 'main', base_revision: base, head_revision: revision,
      can_manage_people: false, assignees: [], reviewers: [], can_merge: true,
    } }));
    await page.route(`${path}/discussion?*`, (route) => route.fulfill({ json: {
      items: [], can_comment: true, can_review: false, next_offset: null, summary: { approved: 0, changes_requested: 0 },
    } }));
    await page.route(`**/api/v1/repos/${repo}/pulls/${pull}/merge-job`, (route) =>
      route.fulfill({ json: { enabled: false, job: null } }),
    );
    await page.route(`**/api/v1/repos/${repo}/pulls/${pull}/merge`, (route) =>
      route.fulfill({ json: { state: 'blocked', can_refresh_source: true, reason: 'The source branch moved.' } }));
    await page.route(`**/api/v1/repos/${repo}/pulls/${pull}/refresh-source`, (route) => {
      expect(route.request().postDataJSON()).toEqual({ head_revision: earlier });
      revision = newer;
      return route.fulfill({ json: { head_revision: revision } });
    });
    const fetched: string[] = [];
    let wrongPin = true;
    await page.route(`**/api/v1/repos/${repo}/revision-statuses?*`, (route) => {
      const requested = new URL(route.request().url()).searchParams.get('revision');
      expect(requested).toBe(revision);
      fetched.push(revision);
      if (revision === newer && wrongPin) {
        wrongPin = false;
        return route.fulfill({ json: { revision: earlier, items: [] } });
      }
      return route.fulfill({ json: {
        revision, items: revision === newer ? [] : [{ context: 'ci/windows', state: 'failure', description: 'An older build failed',
          target_url: 'https://ci.example.test/build/1', updated_at: 1770000000 }],
      } });
    });

    await page.goto(`/dashboard/pulls/${pull}`);
    const checks = page.getByRole('region', { name: 'Source revision statuses' });
    await expect(checks.getByText('An older build failed', { exact: true })).toBeVisible();
    await expect(checks.getByText('Failed', { exact: true })).toBeVisible();
    await expect(checks.getByRole('link', { name: 'Build details for ci/windows' })).toHaveAttribute('rel', 'noopener noreferrer');
    await page.getByRole('button', { name: 'Check merge', exact: true }).click();
    await page.getByRole('button', { name: 'Refresh source revision', exact: true }).click();
    await expect(checks.getByText('An older build failed', { exact: true })).toHaveCount(0);
    await expect(checks.getByText('VersionLab returned statuses for a different revision.')).toBeVisible();
    await checks.getByRole('button', { name: 'Refresh revision statuses' }).click();
    await expect(checks.getByText('No external status reports for this revision.')).toBeVisible();
    expect(fetched).toEqual([earlier, newer, newer]);
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
  });
}
