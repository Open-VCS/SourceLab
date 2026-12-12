import { expect, test } from '@playwright/test';

const catalog = '**/api/v1/admin/preview-catalog';
const fingerprint = 'a'.repeat(64);
const publisher = { fingerprint, name: 'Studio publisher', trusted: true };
const firstID = 'b'.repeat(64);
const secondID = 'c'.repeat(64);
const firstDigest = 'd'.repeat(64);
const secondDigest = 'e'.repeat(64);
const profile = { schema_version: 1, id: 'studio-notes', name: 'Studio Notes',
  description: 'A signed Markdown preview', hook: 'markdown-extension' };

for (const [width, theme] of [[390, 'dark'], [1440, 'light']] as const) {
  test(`production surface reviews suffix changes before activating a version and can roll back at ${width}px`, async ({ page, context, baseURL }) => {
    if (!baseURL) throw new Error('Preview URL required');
    await page.setViewportSize({ width, height: 900 });
    await page.emulateMedia({ colorScheme: theme });
    let active = firstID;
    let mutations = 0;
    await context.addCookies([{ name: 'versionlab_csrf', value: 'catalog-version-csrf', url: baseURL }]);
    await page.route('**/api/v1/auth/me', (route) => route.fulfill({ json: { user: {
      id: '11111111-1111-4111-8111-111111111111', username: 'operator', email: 'operator@example.test', is_admin: true,
    } } }));
    await page.route('**/api/v1/instance', (route) => route.fulfill({ json: {
      name: 'VersionLab', allow_public_registration: false, default_repository_visibility: 'private',
    } }));
    await page.route('**/api/v1/preview-plugins', (route) => route.fulfill({ json: {
      png: false, wav: false, webm: false, glb: false, markdown_extensions: [],
    } }));
    await page.route(catalog, (route) => route.fulfill({ json: { publishers: [publisher], bundles: [
      { id: firstID, publisher_id: fingerprint, manifest_digest: firstDigest, installed: active === firstID, enabled: active === firstID,
        manifest: { ...profile, version: '1.0.0', extensions: ['studionote', 'shared'] } },
      { id: secondID, publisher_id: fingerprint, manifest_digest: secondDigest, installed: active === secondID, enabled: active === secondID,
        manifest: { ...profile, version: '2.0.0', extensions: ['studiohandbook', 'shared'] } },
    ] } }));
    await page.route(`${catalog}/packages/*/switch-version`, (route) => {
      mutations++;
      expect(route.request().method()).toBe('POST');
      expect(route.request().headers()['x-csrf-token']).toBe('catalog-version-csrf');
      const [next, currentDigest, targetDigest] = active === firstID ?
        [secondID, firstDigest, secondDigest] : [firstID, secondDigest, firstDigest];
      expect(route.request().url()).toContain(`/packages/${next}/switch-version`);
      expect(route.request().postDataJSON()).toEqual({
        current_id: active, current_digest: currentDigest, target_digest: targetDigest, enabled: true,
      });
      if (mutations === 1) return route.fulfill({ status: 409, json: { error: 'conflicts with an active filename extension' } });
      active = next;
      return route.fulfill({ status: 204 });
    });
    await page.goto('/admin/plugins');
    const packageVersion = (version: string) => page.getByRole('article').filter({
      has: page.getByRole('heading', { name: `Studio Notes ${version}`, exact: true }),
    });
    const v1 = packageVersion('1.0.0');
    const v2 = packageVersion('2.0.0');
    await expect(v1.getByText('Enabled', { exact: true })).toBeVisible();
    const reviewButton = v2.getByRole('button', { name: 'Review version switch…' });
    await reviewButton.click();
    const review = v2.getByRole('region', { name: 'Review version switch' });
    await expect(review).toContainText('Added Markdown preview suffixes: .studiohandbook.');
    await expect(review).toContainText('Removed Markdown preview suffixes: .studionote.');
    expect(mutations).toBe(0);
    await review.getByRole('button', { name: 'Cancel' }).click();
    await expect(review).toHaveCount(0);
    expect(mutations).toBe(0);
    await reviewButton.click();
    await review.getByRole('button', { name: 'Switch version', exact: true }).click();
    await expect(page.getByRole('alert')).toContainText('active filename extension');
    await expect(v1.getByText('Enabled', { exact: true })).toBeVisible();
    await review.getByRole('button', { name: 'Switch version', exact: true }).click();
    await expect(v2.getByText('Enabled', { exact: true })).toBeVisible();
    await v1.getByRole('button', { name: 'Review version switch…' }).click();
    await v1.getByRole('button', { name: 'Switch version', exact: true }).click();
    await expect(v1.getByText('Enabled', { exact: true })).toBeVisible();
    expect(mutations).toBe(3);
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
  });
}
