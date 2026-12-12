import { readFile } from 'node:fs/promises';
import { expect, test } from '@playwright/test';

const repoId = '00000000-0000-4000-8000-000000000042';
const packageId = '00000000-0000-4000-8000-000000000055';
const downloadHref = `/api/v1/repos/${repoId}/package-download?id=${packageId}`;
const timestamp = '2026-12-07T18:20:00Z';
const filename = 'renderer-build.tar';
const payload = 'Native browser attachment fixture.';

for (const width of [1440, 390]) {
  test(`production surface: package attachments use native authenticated downloads at ${width}px`, async ({ page, context, baseURL }) => {
    if (!baseURL) throw new Error('Expected a preview URL');
    await page.setViewportSize({ width, height: 844 });
    await context.addCookies([{ name: 'versionlab_session', value: 'test-session', httpOnly: true, url: baseURL }]);
    await page.addInitScript(() => {
      Response.prototype.blob = () => { throw new Error('Package download must not create a JavaScript Blob'); };
      URL.createObjectURL = () => { throw new Error('Package download must not create an object URL'); };
    });
    await page.route('**/api/v1/instance', (route) => route.fulfill({ json: {
      name: 'VersionLab', allow_public_registration: true, default_repository_visibility: 'private',
    } }));
    await page.route('**/api/v1/auth/me', (route) => route.fulfill({ json: { user: {
      id: '00000000-0000-4000-8000-000000000045', username: 'river', email: 'river@example.test',
    } } }));
    await page.route('**/api/v1/repos/by-path/river/renderer', (route) => route.fulfill({ json: {
      id: repoId, project_id: '00000000-0000-4000-8000-000000000043', owner: 'river', slug: 'renderer',
      description: '', visibility: 'private', archived: false, issues_enabled: true, pulls_enabled: true,
      provisioning_state: 'active', lore_remote_name: 'river/renderer', lore_remote_url: null, created_at: timestamp,
    } }));
    await page.route(`**/api/v1/repos/${repoId}/permissions`, (route) => route.fulfill({ json: {
      can_view: true, can_write: true, can_admin: true, can_create_issue: true,
      archived: false, issues_enabled: true, pulls_enabled: true,
    } }));
    await page.route(`**/api/v1/repos/${repoId}/open-counts`, (route) =>
      route.fulfill({ json: { open_issues: 0, open_pull_requests: 0 } }),
    );
    await page.route(`**/api/v1/repos/${repoId}/packages?*`, (route) => route.fulfill({ json: {
      packages: [{
        id: packageId, name: 'renderer-build', version: '1.0.0', filename, sha256: 'a'.repeat(64),
        size_bytes: 129 * 1024 * 1024, created_at: timestamp, download_url: 'https://invalid.example/untrusted',
      }],
      total: 1, can_publish: true, max_file_bytes: 256 * 1024 * 1024,
    } }));
    let available = true;
    let requests = 0;
    await context.route(`**${downloadHref}`, async (route) => {
      requests++;
      expect(route.request().method()).toBe('GET');
      expect(route.request().isNavigationRequest()).toBe(true);
      expect((await route.request().allHeaders()).cookie).toContain('versionlab_session=test-session');
      if (!available) return route.fulfill({ status: 404, json: { error: 'package not found' } });
      return route.fulfill({
        contentType: 'application/octet-stream', body: payload,
        headers: { 'content-disposition': `attachment; filename="${filename}"` },
      });
    });
    await page.goto('/river/renderer/packages');
    const downloadLink = page.getByRole('link', { name: 'Download file' });
    await expect(downloadLink).toHaveAttribute('href', downloadHref);
    await expect(page.getByText('129 MiB', { exact: false })).toBeVisible();
    expect(requests).toBe(0);
    const downloadEvent = page.waitForEvent('download');
    await downloadLink.click();
    const download = await downloadEvent;
    expect(download.suggestedFilename()).toBe(filename);
    const path = await download.path();
    expect(await readFile(path, 'utf8')).toBe(payload);
    expect(requests).toBe(1);

    // If the viewer's grant is revoked after listing, the browser displays
    // the server's response separately. It must not download the error.
    available = false;
    const popupEvent = page.waitForEvent('popup');
    await downloadLink.click();
    const failure = await popupEvent;
    await expect(failure.getByText('package not found', { exact: false })).toBeVisible();
    await failure.close();
    await expect(downloadLink).toBeVisible();
    await page.getByRole('button', { name: 'Publish a package' }).click();
    await expect(page.getByText('Maximum file size: 256 MiB.')).toBeVisible();
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
  });
}
