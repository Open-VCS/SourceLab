import { expect, test } from './fixture';

const repoId = '00000000-0000-4000-8000-000000000040';
const path = '/river/renderer';
const user = { id: '00000000-0000-4000-8000-000000000042', username: 'river', email: 'river@example.test' };
const repo = {
  id: repoId, project_id: '00000000-0000-4000-8000-000000000041',
  owner: 'river', slug: 'renderer', description: 'Pull request tabs',
  visibility: 'public', archived: false, issues_enabled: true, pulls_enabled: true,
  provisioning_state: 'active', lore_remote_name: 'river/renderer', lore_remote_url: null,
  created_at: '2026-12-01T00:00:00Z',
};
const pull = (id: string, title: string, state: string, draft = false) => ({
  id, title, state, draft, href: `/dashboard/pulls/${id}`, source_branch: 'feature', target_branch: 'main',
  updated_at: '2026-12-01T00:00:00Z',
});

for (const width of [1440, 390]) {
  test(`repository pull requests filter by status, including drafts, at ${width}px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 850 });
    await page.route('**/api/v1/auth/me', route => route.fulfill({ json: { user } }));
    await page.route(`**/api/v1/repos/by-path${path}`, route => route.fulfill({ json: repo }));
    await page.route(`**/api/v1/repos/${repoId}/permissions`, route => route.fulfill({ json: {
      can_view: true, can_write: width > 400, can_admin: false, can_create_issue: false,
      archived: false, issues_enabled: true, pulls_enabled: true,
    } }));
    await page.route(`**/api/v1/repos/${repoId}/branches`, route => route.fulfill({ json: { branches: [
      { id: 'main', name: 'main', category: '', revision: 'a'.repeat(64), current: true },
      { id: 'feature', name: 'feature', category: '', revision: 'b'.repeat(64), current: false },
    ] } }));
    await page.route(`**/api/v1/repos/${repoId}/pulls?*`, route => {
      const query = new URL(route.request().url()).searchParams;
      expect(route.request().method()).toBe('GET');
      const state = query.get('state');
      const offset = query.get('offset');
      if (state === 'open') return route.fulfill({ json: offset === '0' ? {
        items: [pull('open', 'Open revision', 'open'), pull('draft', 'Draft revision', 'open', true)], next_offset: 25,
      } : { items: [pull('next', 'Next open revision', 'open')], next_offset: null } });
      expect(offset).toBe('0');
      expect(state).toBe('closed');
      return route.fulfill({ json: { items: [
        pull('merged', 'Merged revision', 'merged'), pull('closed', 'Closed without merging', 'closed'),
      ], next_offset: null } });
    });

    await page.goto(`${path}?view=pulls`);
    const tabs = page.getByRole('navigation', { name: 'Pull request status' });
    const open = tabs.getByRole('link', { name: 'Open', exact: true });
    await expect(tabs.getByRole('link')).toHaveCount(2);
    await expect(tabs.getByRole('link', { name: 'Merged', exact: true })).toHaveCount(0);
    const closed = tabs.getByRole('link', { name: 'Closed', exact: true });
    await expect(open).toHaveAttribute('aria-current', 'page');
    await expect(page.getByRole('link', { name: 'Open revision', exact: true })).toBeVisible();
    await expect(page.getByRole('listitem').filter({ hasText: 'Draft revision' })).toContainText('Draft');
    const create = page.getByRole('link', { name: 'New pull request' });
    if (width > 400) await expect(create).toHaveAttribute('href', `${path}/pulls/new`);
    else await expect(create).toHaveCount(0);
    await page.getByRole('button', { name: 'Load more' }).click();
    await expect(page.getByRole('link', { name: 'Next open revision' })).toBeVisible();

    await expect(page.getByRole('link', { name: 'Merged revision' })).toHaveCount(0);
    await closed.press('Enter');
    await expect(page).toHaveURL(/view=pulls&state=closed$/);
    await expect(closed).toHaveAttribute('aria-current', 'page');
    await expect(page.getByRole('link', { name: 'Closed without merging' })).toBeVisible();
    const mergedRow = page.getByRole('listitem').filter({ hasText: 'Merged revision' });
    await expect(mergedRow.getByText('merged', { exact: true })).toBeVisible();
    await expect(closed).toBeFocused();
    await page.keyboard.press('Tab');
    const mergedLink = mergedRow.getByRole('link', { name: 'Merged revision' });
    await expect(mergedLink).toBeFocused();
    await expect(mergedLink).toHaveAttribute('href', `${path}/pulls/merged`);
    await expect(mergedRow.getByText('feature', { exact: true })).toBeVisible();
    await expect(mergedRow.getByText('main', { exact: true })).toBeVisible();
    for (const viewport of [width, 320]) {
      await page.setViewportSize({ width: viewport, height: 850 });
      await page.emulateMedia({ colorScheme: width === 390 ? 'dark' : 'light' });
      expect(await mergedLink.evaluate((link) => link.getBoundingClientRect().height)).toBeGreaterThanOrEqual(viewport < 640 ? 44 : 32);
      expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(viewport);
    }
    await page.setViewportSize({ width, height: 850 });
    await expect(page.getByRole('link', { name: 'Draft revision' })).toHaveCount(0);
    await expect(page.getByRole('link', { name: 'Open revision', exact: true })).toHaveCount(0);
    await expect(page.getByRole('button', { name: 'Load more' })).toHaveCount(0);

    await page.reload();
    await expect(closed).toHaveAttribute('aria-current', 'page');
    await expect(page.getByRole('link', { name: 'Merged revision' })).toBeVisible();
    await page.goBack();
    await expect(open).toHaveAttribute('aria-current', 'page');
    await expect(page.getByRole('link', { name: 'Open revision', exact: true })).toBeVisible();
    await page.goto(`${path}?view=pulls&state=merged`);
    await expect(closed).toHaveAttribute('aria-current', 'page');
    await expect(page.getByRole('link', { name: 'Merged revision' })).toBeVisible();
    if (width < 400) expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
  });
}
