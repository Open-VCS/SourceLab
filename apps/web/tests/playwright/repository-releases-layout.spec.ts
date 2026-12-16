import { expect, type Page, test } from './fixture';

const id = '10000000-0000-4000-8000-000000000061';
const path = '/river/studio/releases';
const firstReleaseId = '10000000-0000-4000-8000-000000000001';
const branch = 'a'.repeat(32);
const revision = 'b'.repeat(64);
const sourceArchive = `/api/v1/repos/${id}/branches/${branch}/snapshot?revision=${revision}`;
const now = '2026-12-16T00:00:00Z';
const title = 'VehicleMaterialInterfaceOverrideCompatibilityForCrossPlatformAssetPipelines'.repeat(2);
const longNotes = [
  '## Distribution notes',
  'Build results for the current platform.',
  ['| Windows runtime | Linux runtime | Build worker | Source stamp | Smoke status |', '| --- | --- | --- | --- | --- |', '| Completed | Completed | Verified build worker | Stable version archive | Approved |'].join('\n'),
  ['```text', `UnrealEditor-Cmd.exe ${'w'.repeat(120)}`, '```'].join('\n'),
].join('\n\n');
const release = {
  id: firstReleaseId, version: `v1.2.3-ci.${'w'.repeat(50)}`, title, notes: longNotes,
  branch_id: branch, branch_name: `feature-${'w'.repeat(42)}`, revision,
  created_at: now, updated_at: now, download_url: sourceArchive,
};
const regular = { ...release, id: '20000000-0000-4000-8000-000000000002', version: 'v1.2.2', branch_name: 'stable', title: 'Normal maintenance release', notes: 'Build and documentation updates.' };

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

for (const width of [320, 390, 1440]) {
  test(`production surface: release cards contain wide Markdown at ${width}px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 850 });
    await page.emulateMedia({ colorScheme: width === 390 ? 'dark' : 'light' });
    await mockRepository(page);
    await page.route((url) => url.pathname === `/api/v1/repos/${id}/releases`, (route) => {
      const selected = new URL(route.request().url()).searchParams.get('id');
      const releases = selected ? [release] : [release, regular];
      return route.fulfill({ json: { releases, total: 2, can_publish: false, can_edit: false } });
    });
    await page.goto(path);
    const detailLink = page.getByRole('link', { name: title, exact: true });
    await expect(detailLink).toHaveAttribute('href', `${path}?id=${firstReleaseId}`);
    const normal = page.getByRole('heading', { name: regular.title, exact: true });
    await expect(normal).toBeVisible();
    await expect(page.getByText(regular.notes, { exact: true })).toBeVisible();
    await page.evaluate(() => document.fonts.ready);
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);

    await detailLink.press('Enter');
    await expect(page).toHaveURL((url) => url.searchParams.get('id') === firstReleaseId);
    await expect(normal).toHaveCount(0);
    const table = page.getByRole('table');
    const tableScroller = page.locator('.table-scroll').filter({ has: table });
    const codeScroller = page.locator('pre').filter({ hasText: 'UnrealEditor-Cmd.exe' });
    await expect(page.getByRole('heading', { name: 'Distribution notes' })).toBeVisible();
    await expect(table.getByRole('cell', { name: 'Approved' })).toBeVisible();
    await expect(codeScroller).toBeVisible();
    const download = page.getByRole('link', { name: 'Download source ZIP' });
    await expect(download).toHaveAttribute('href', sourceArchive);
    const pinnedCode = page.getByRole('link', { name: revision.slice(0, 12), exact: true });
    await expect(pinnedCode).toHaveAttribute('href', `/river/studio?branch=${branch}&revision=${revision}`);

    await page.evaluate(() => document.fonts.ready);
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
    for (const control of [page.getByRole('heading', { name: title }), tableScroller, codeScroller, download]) {
      const box = await control.boundingBox();
      if (!box) throw new Error('Missing release card content');
      expect(box.x + box.width).toBeLessThanOrEqual(width);
    }

    if (width < 640) {
      // The content should remain available by keyboard, not merely clipped.
      await pinnedCode.press('Tab');
      for (const scrollable of [tableScroller, codeScroller]) {
        expect(await scrollable.evaluate((element) => element.scrollWidth > element.clientWidth)).toBe(true);
        await expect(scrollable).toBeFocused();
        await page.keyboard.press('ArrowRight');
        await expect.poll(() => scrollable.evaluate((element) => element.scrollLeft)).toBeGreaterThan(0);
        await page.keyboard.press('Tab');
      }
      await expect(download).toBeFocused();
    }
    await page.getByRole('link', { name: 'All releases' }).press('Enter');
    await expect(normal).toBeVisible();
  });
}
