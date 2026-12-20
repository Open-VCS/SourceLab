import { type BrowserContext, expect, type Page, test } from './fixture';

const repoId = '00000000-0000-4000-8000-000000000042';
const main = { id: 'a'.repeat(32), name: 'main', category: '', revision: '1'.repeat(64), current: false };
const feature = { id: 'b'.repeat(32), name: 'Camera', category: 'Feature', revision: '2'.repeat(64), current: false };
const release = { id: 'c'.repeat(32), name: 'Release', category: '', revision: '3'.repeat(64), current: false };
const newBranch = { id: 'd'.repeat(32), name: 'Tools/Lighting', category: '', revision: main.revision, current: false };
const route = '/river/renderer/branches';

async function setupCatalog(page: Page, context: BrowserContext, baseURL: string | undefined, featureName = feature.name) {
  if (!baseURL) throw new Error('Preview URL is required');
  await page.clock.setFixedTime(new Date('2026-12-07T18:00:00Z'));
  await context.addCookies([
    { name: 'sourcelab_csrf', value: 'test-csrf', url: baseURL },
    { name: 'sourcelab_session', value: 'test-session', httpOnly: true, url: baseURL },
  ]);
  await page.route('**/api/v1/auth/me', (request) => request.fulfill({ json: { user: {
    id: '00000000-0000-4000-8000-000000000045',
    username: 'river',
    email: 'river@example.test',
  } } }));
  await page.route('**/api/v1/repos/by-path/river/renderer', (request) => request.fulfill({ json: {
    id: repoId, project_id: '00000000-0000-4000-8000-000000000043', owner: 'river', slug: 'renderer',
    description: '', visibility: 'private', archived: false, issues_enabled: true, pulls_enabled: true,
    provisioning_state: 'active', lore_remote_name: 'river/renderer', lore_remote_url: null, created_at: '2025-12-01T00:00:00Z',
  } }));
  await page.route(`**/api/v1/repos/${repoId}/permissions`, (request) => request.fulfill({ json: {
    can_view: true, can_write: true, can_admin: true, can_create_issue: true,
    archived: false, issues_enabled: true, pulls_enabled: true,
  } }));
  await page.route(`**/api/v1/repos/${repoId}/branch-catalog*`, (request) => request.fulfill({ json: {
    branches: [main, { ...feature, name: featureName }, release], default_id: main.id, can_publish: true,
  } }));
  await page.route('**/branches/*/tip?*', (request) => {
    const url = new URL(request.request().url());
    return request.fulfill({ json: {
      revision: url.searchParams.get('revision'),
      summary: url.pathname.includes(release.id) ? 'Freeze renderer API' : 'Update source',
      committed_at: url.pathname.includes(release.id) ? '2025-07-02T00:00:00Z' : '2026-12-06T00:00:00Z',
    } });
  });
  await page.route(`**/api/v1/repos/${repoId}/branches`, (request) => {
    expect(request.request().method()).toBe('POST');
    expect(request.request().headers()['x-csrf-token']).toBe('test-csrf');
    expect(request.request().postDataJSON()).toEqual({ name: newBranch.name, from: main.id, revision: main.revision });
    return request.fulfill({ status: 201, json: newBranch });
  });
  await page.route('**/branches/*/actions?*', (request) => {
    const url = new URL(request.request().url());
    if (url.pathname.includes(feature.id)) {
      expect(url.searchParams.get('revision')).toBe(feature.revision);
      expect(url.searchParams.get('base')).toBe(main.revision);
    }
    return request.fulfill({ json: {
      counts: url.pathname.includes(feature.id) ? { behind: 2, ahead: 4 } : null,
      protected: url.pathname.includes(release.id),
    } });
  });
}

for (const width of [320, 1440]) {
  test(`branch actions remain visible and keyboard accessible for long names at ${width}px`, async ({ page, context, baseURL }) => {
    const name = 'CameraReplicationInterpolationDedicatedServerLateJoinCorrectionsStableForQAProjectIntegration';
    await page.setViewportSize({ width, height: 680 });
    await page.emulateMedia({ colorScheme: width === 320 ? 'dark' : 'light' });
    await context.grantPermissions(['clipboard-write']);
    await setupCatalog(page, context, baseURL, name);
    await page.goto(route);

    const row = page.getByRole('listitem').filter({ has: page.getByRole('link', { name: `Feature/${name}`, exact: true }) });
    await expect(row.getByText('Behind', { exact: true })).toHaveCount(1);
    const tabs = page.getByRole('navigation', { name: 'Branch views' }).getByRole('link');
    await expect(tabs).toHaveCount(4);
    expect(await tabs.evaluateAll((links) => new Set(links.map((link) => link.getBoundingClientRect().top)).size)).toBe(1);
    await row.getByRole('button', { name: `Copy Feature/${name}` }).click();
    await expect(page.getByRole('status').filter({ hasText: `Copied Feature/${name}.` })).toBeVisible();
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);

    const trigger = row.locator('summary');
    const archive = row.getByRole('button', { name: 'Archive branch' });
    await trigger.press('Enter');
    await expect(archive).toBeInViewport({ ratio: 1 });
    await archive.press('Tab');
    await expect(page.getByRole('link', { name: 'Release', exact: true })).toBeFocused();
    await expect(archive).toBeHidden();

    await trigger.press('Enter');
    await row.getByRole('button', { name: 'Protect branch' }).press('Enter');
    await expect(page.getByRole('dialog', { name: 'Protect this branch?' })).toBeVisible();
    await page.keyboard.press('Escape');
    await expect(trigger).toBeFocused();
    await expect(archive).toBeHidden();
  });
}

test('production surface filters Lore branch activity and publishes a pinned branch', async ({ page, context, baseURL }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await setupCatalog(page, context, baseURL);
  let archiveRequests = 0;
  await page.route(`**/branches/${feature.id}/archive`, (request) => {
    expect(request.request().method()).toBe('POST');
    expect(request.request().headers()['x-csrf-token']).toBe('test-csrf');
    expect(request.request().postDataJSON()).toEqual({ revision: feature.revision });
    archiveRequests++;
    if (archiveRequests === 1) {
      return request.fulfill({ status: 409, json: { error: 'The branch tip changed; refresh and try again.' } });
    }
    return request.fulfill({ status: 204 });
  });
  await context.route(`**/branches/${feature.id}/snapshot?*`, async (request) => {
    expect(new URL(request.request().url()).searchParams.get('revision')).toBe(feature.revision);
    expect((await request.request().allHeaders()).cookie).toContain('sourcelab_session=test-session');
    return request.fulfill({
      contentType: 'application/zip', body: 'PK zip fixture',
      headers: { 'content-disposition': `attachment; filename="renderer-${feature.revision.slice(0, 12)}.zip"` },
    });
  });
  await page.goto(route);
  const active = page.getByRole('region', { name: 'Active branches' });
  const stale = page.getByRole('region', { name: 'Stale branches' });
  await expect(active.getByText('Default', { exact: true })).toBeVisible();
  await active.locator('summary[aria-label="Actions for main"]').click();
  const defaultArchive = active.getByRole('button', { name: 'Archive branch', exact: true });
  await expect(defaultArchive).toBeDisabled();
  await expect(defaultArchive).toHaveAccessibleDescription(/The default branch cannot be archived/);
  await page.keyboard.press('Escape');
  await expect(active.getByRole('link', { name: 'Feature/Camera', exact: true })).toHaveAttribute('href', `/river/renderer?branch=${feature.id}&revision=${feature.revision}`);
  await expect(stale.getByText('Freeze renderer API', { exact: false })).toBeVisible();
  const featureRow = active.getByRole('listitem').filter({ has: page.getByRole('link', { name: 'Feature/Camera', exact: true }) });
  await expect(featureRow.getByText('Behind', { exact: true })).toHaveCount(1);
  await expect(featureRow.getByText('Ahead', { exact: true })).toHaveCount(1);
  const download = page.waitForEvent('download');
  await featureRow.getByRole('link', { name: 'Download ZIP for Feature/Camera' }).click();
  expect((await download).suggestedFilename()).toBe(`renderer-${feature.revision.slice(0, 12)}.zip`);
  const protectedRow = stale.getByRole('listitem').filter({ has: page.getByRole('link', { name: 'Release', exact: true }) });
  await expect(protectedRow.getByText('Protected', { exact: true })).toBeVisible();
  await protectedRow.getByText('⋮', { exact: true }).click();
  await expect(protectedRow.getByRole('link', { name: 'Compare' })).toBeVisible();
  const protectedArchive = protectedRow.getByRole('button', { name: 'Archive branch' });
  await expect(protectedArchive).toBeDisabled();
  await expect(protectedArchive).toHaveAccessibleDescription(/Native protection must be removed/);
  await page.keyboard.press('Escape');
  const all = page.getByRole('link', { name: 'All', exact: true });
  await all.press('Enter');
  await expect(all).toHaveAttribute('aria-current', 'page');
  await expect(all).toBeFocused();
  await page.getByRole('searchbox', { name: 'Filter by branch name' }).fill('camera');
  await page.getByRole('button', { name: 'Search branches' }).click();
  await expect(page.getByRole('link', { name: 'Feature/Camera', exact: true })).toBeVisible();
  await expect(page.getByRole('link', { name: 'Release', exact: true })).toHaveCount(0);
  await expect(page.getByRole('button', { name: 'Search branches' })).toBeFocused();
  await page.getByRole('button', { name: 'New branch' }).click();
  await expect(page.getByRole('dialog')).toBeVisible();
  await expect(page.getByRole('textbox', { name: 'Branch name' })).toBeFocused();
  await page.getByRole('textbox', { name: 'Branch name' }).fill(newBranch.name);
  await page.getByRole('button', { name: 'Create branch' }).click();
  await expect(page.getByRole('dialog')).toHaveCount(0);
  await expect(page.getByRole('link', { name: newBranch.name, exact: true })).toBeVisible();
  const visibleFeature = page.getByRole('listitem').filter({ has: page.getByRole('link', { name: 'Feature/Camera', exact: true }) });
  await visibleFeature.getByText('⋮', { exact: true }).click();
  const menuArchive = visibleFeature.getByRole('button', { name: 'Archive branch' });
  await menuArchive.click();
  await page.getByRole('dialog', { name: 'Archive branch?' }).getByRole('button', { name: 'Cancel' }).click();
  await expect(visibleFeature.locator('summary')).toBeFocused();
  expect(archiveRequests).toBe(0);
  const dialog = page.getByRole('dialog', { name: 'Archive branch?' });
  const confirm = dialog.getByRole('button', { name: 'Archive branch', exact: true });
  const confirmation = dialog.getByRole('textbox', { name: 'Type the full branch name to confirm' });
  await visibleFeature.getByText('⋮', { exact: true }).click();
  await menuArchive.click();
  await expect(confirm).toBeDisabled();
  await confirmation.fill('Camera');
  await expect(confirm).toBeDisabled();
  await confirmation.fill('Feature/Camera');
  await confirm.click();
  await expect(dialog.getByRole('alert')).toContainText('The branch tip changed');
  await expect(confirm).toHaveCount(0);
  await dialog.getByRole('button', { name: 'Refresh branches' }).click();
  await expect(dialog).toBeHidden();
  await expect(page).toHaveURL(new RegExp(`[?&]check_branch=${feature.id}(?:&|$)`));
  await expect(visibleFeature.getByRole('link', { name: 'Feature/Camera', exact: true })).toBeVisible();
  await visibleFeature.getByText('⋮', { exact: true }).click();
  await menuArchive.click();
  await expect(confirm).toBeDisabled();
  await confirmation.fill('Feature/Camera');
  await confirm.click();
  await expect(page.getByText('Archived Feature/Camera.', { exact: true })).toBeVisible();
  await expect(visibleFeature).toHaveCount(0);
  expect(archiveRequests).toBe(2);
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(390);

  // Releases share the browser-managed attachment, using their original pin.
  await page.route(`**/api/v1/repos/${repoId}/releases?*`, (request) => request.fulfill({ json: {
    releases: [{
      id: '00000000-0000-4000-8000-000000000046', version: 'v1.0.0', title: 'First release', notes: '',
      branch_id: release.id, branch_name: release.name, revision: release.revision,
      created_at: '2025-07-02T00:00:00Z', updated_at: '2025-07-02T00:00:00Z',
      download_url: `/api/v1/repos/${repoId}/branches/${release.id}/snapshot?revision=${release.revision}`,
    }], total: 1, can_publish: false, can_edit: false,
  } }));
  let releaseUnavailable = true;
  await context.route(`**/branches/${release.id}/snapshot?*`, async (request) => {
    expect(new URL(request.request().url()).searchParams.get('revision')).toBe(release.revision);
    expect((await request.request().allHeaders()).cookie).toContain('sourcelab_session=test-session');
    if (releaseUnavailable) return request.fulfill({ status: 503, json: { error: 'Unable to read the pinned Lore tree' } });
    return request.fulfill({
      contentType: 'application/zip', body: 'PK release fixture',
      headers: { 'content-disposition': `attachment; filename="renderer-${release.revision.slice(0, 12)}.zip"` },
    });
  });
  await page.goto('/river/renderer/releases');
  const releaseControl = page.getByRole('link', { name: 'Download source ZIP' });
  const resultPage = page.waitForEvent('popup');
  await releaseControl.click();
  const failurePage = await resultPage;
  await failurePage.waitForURL(`**/branches/${release.id}/snapshot?*`);
  await expect(failurePage.getByText('Unable to read the pinned Lore tree', { exact: false })).toBeVisible();
  await failurePage.close();
  await expect(page.getByRole('heading', { name: 'Releases', exact: true })).toBeVisible();
  releaseUnavailable = false;
  const releaseDownload = page.waitForEvent('download');
  await releaseControl.click();
  expect((await releaseDownload).suggestedFilename()).toBe(`renderer-${release.revision.slice(0, 12)}.zip`);
});
