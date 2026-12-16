import { expect, type Page, test } from './fixture';

const id = '10000000-0000-4000-8000-000000000061';
const path = '/river/studio/releases';
const pagerError = 'The release list is temporarily unavailable. Try again.';
const now = '2026-12-16T00:00:00Z';
const recent = Array.from({ length: 20 }, (_, i) => ({
  id: `20000000-0000-4000-8000-${String(i).padStart(12, '0')}`,
  version: `v1.2.${21 - i}`, title: `Stable release ${21 - i}`,
  notes: 'Build and documentation updates for the current release.',
  branch_id: 'a'.repeat(32), branch_name: 'stable', revision: 'b'.repeat(64),
  created_at: now, updated_at: now,
}));
const older = { ...recent[0], id: '30000000-0000-4000-8000-000000000001', version: 'v1.2.1', title: 'Earlier platform build' };
const list = { releases: recent, total: 21, can_publish: false, can_edit: false };

async function mockRepository(page: Page) {
  await page.route('**/api/v1/auth/me', (route) => route.fulfill({ json: { user: { id, username: 'river', email: 'river@example.test' } } }));
  await page.route('**/api/v1/instance', (route) => route.fulfill({ json: { name: 'SourceLab' } }));
  await page.route('**/api/v1/repos/by-path/river/studio', (route) => route.fulfill({ json: {
    id, project_id: id, owner: 'river', slug: 'studio', description: '', visibility: 'public',
    archived: false, issues_enabled: true, pulls_enabled: true, provisioning_state: 'active',
    lore_remote_name: 'river/studio', lore_remote_url: null, created_at: now,
  } }));
  await page.route(`**/api/v1/repos/${id}/permissions`, (route) => route.fulfill({ json: {
    can_view: true, can_write: false, can_admin: false, archived: false, issues_enabled: true, pulls_enabled: true,
  } }));
}

for (const width of [320, 1440]) {
  test(`production surface: release pagination keeps errors and keyboard retry together at ${width}px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 850 });
    await page.emulateMedia({ colorScheme: width === 320 ? 'dark' : 'light' });
    await mockRepository(page);
    const firstResponse = Promise.withResolvers<void>();
    const retryResponse = Promise.withResolvers<void>();
    let attempts = 0;
    await page.route((url) => url.pathname === `/api/v1/repos/${id}/releases`, async (route) => {
      const url = new URL(route.request().url());
      if (!url.searchParams.has('offset')) return route.fulfill({ json: list });
      expect(url.searchParams.get('offset')).toBe('20');
      if (++attempts === 1) {
        await firstResponse.promise;
        return route.fulfill({ status: 503, json: { error: pagerError } });
      }
      await retryResponse.promise;
      return route.fulfill({ json: { ...list, releases: [older] } });
    });

    await page.goto(path);
    const loaded = page.getByRole('heading', { name: /^Stable release / });
    await expect(loaded).toHaveCount(20);
    const more = page.getByRole('button', { name: 'Load more releases' });
    const waiting = page.getByRole('button', { name: 'Loading…' });
    await more.scrollIntoViewIfNeeded();
    await more.press('Enter');
    try {
      await expect(waiting).toBeDisabled();
    } finally {
      firstResponse.resolve();
    }

    const alert = page.getByRole('alert').filter({ hasText: pagerError });
    await expect(alert).toHaveCount(1);
    await expect(alert).toBeInViewport();
    await expect(loaded).toHaveCount(20);
    const retry = page.getByRole('button', { name: 'Retry loading releases' });
    await expect(retry).toBeInViewport();
    await expect(retry).toBeFocused();
    await expect(retry).toHaveAccessibleDescription(pagerError);
    await page.keyboard.press('Enter');

    try {
      await expect(waiting).toBeDisabled();
      await expect(waiting).toBeFocused();
      await expect(page.getByRole('status').filter({ hasText: 'Loading more releases…' })).toHaveCount(1);
      await expect(alert).toHaveCount(0);
      await page.keyboard.press('Enter');
    } finally {
      retryResponse.resolve();
    }

    await expect(page.getByRole('heading', { name: older.title, exact: true })).toBeVisible();
    await expect(loaded).toHaveCount(20);
    await expect(retry).toHaveCount(0);
    await expect(more).toHaveCount(0);
    expect(attempts).toBe(2);
  });
}
