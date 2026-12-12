import { expect, test } from '@playwright/test';

const publicURL = 'https://publisher.example.test/preview-package.json';
const catalog = '**/api/v1/admin/preview-catalog';
const fingerprint = 'a'.repeat(64);
const publisher = { fingerprint, name: 'Studio publisher', trusted: true };
const revoked = { fingerprint: 'b'.repeat(64), name: 'Revoked publisher', trusted: false };
const bundle = {
  id: 'c'.repeat(64), publisher_id: fingerprint, manifest_digest: 'd'.repeat(64), installed: false, enabled: false,
  manifest: { schema_version: 1, id: 'studio-notes', version: '1.0.0', name: 'Studio Notes',
    description: 'A signed Markdown preview', hook: 'markdown-extension', extensions: ['studionote'] },
};

for (const [width, theme] of [[390, 'dark'], [1440, 'light']] as const) {
  test(`production surface imports a public signed preview package by URL at ${width}px`, async ({ page, context, baseURL }) => {
    if (!baseURL) throw new Error('Preview URL required');
    await page.setViewportSize({ width, height: 900 });
    await page.emulateMedia({ colorScheme: theme });
    let requests = 0;
    let imported = false;
    let admin = true;
    let browserEgress = 0;
    await context.addCookies([{ name: 'versionlab_csrf', value: 'catalog-fixture-csrf', url: baseURL }]);
    await page.route(publicURL, (route) => {
      browserEgress++;
      return route.abort();
    });
    await page.route('**/api/v1/auth/me', (route) => route.fulfill({ json: { user: {
      id: '11111111-1111-4111-8111-111111111111', username: 'operator', email: 'operator@example.test', is_admin: admin,
    } } }));
    await page.route('**/api/v1/instance', (route) => route.fulfill({ json: {
      name: 'VersionLab', allow_public_registration: false, default_repository_visibility: 'private',
    } }));
    await page.route('**/api/v1/preview-plugins', (route) => route.fulfill({ json: { png: false, wav: false, webm: false, glb: false, markdown_extensions: [] } }));
    await page.route(catalog, (route) => route.fulfill({ json: { publishers: [publisher, revoked], bundles: imported ? [bundle] : [] } }));
    await page.route(`${catalog}/packages/import-url`, (route) => {
      requests++;
      expect(route.request().method()).toBe('POST');
      expect(route.request().headers()['x-csrf-token']).toBe('catalog-fixture-csrf');
      expect(route.request().postDataJSON()).toEqual({ url: publicURL, publisher_fingerprint: fingerprint });
      if (requests === 1) return route.fulfill({ status: 502, json: { error: 'could not retrieve the signed package from that URL' } });
      imported = true;
      return route.fulfill({ status: 204 });
    });

    await page.goto('/admin/plugins');
    const address = page.getByLabel('Public HTTPS package URL');
    const fetch = page.getByRole('button', { name: 'Fetch and verify package' });
    const signer = page.getByLabel('Trusted publisher');
    await expect(fetch).toBeDisabled();
    await expect(signer.getByRole('option', { name: /Revoked publisher/ })).toHaveCount(0);
    await address.fill(publicURL);
    await signer.selectOption(fingerprint);
    expect(requests).toBe(0);
    expect(browserEgress).toBe(0);

    await fetch.click();
    await expect(page.getByRole('alert')).toContainText('could not retrieve');
    await expect(address).toHaveValue(publicURL);
    await fetch.click();
    await expect(page.getByRole('status')).toContainText('Import does not install or enable packages');
    const packs = page.getByRole('region', { name: 'Packages', exact: true });
    await expect(packs.getByRole('heading', { name: /Studio Notes/ })).toBeVisible();
    await expect(packs.getByText('Available', { exact: true })).toBeVisible();
    await expect(packs.getByRole('button', { name: 'Install', exact: true })).toBeVisible();
    await expect(packs.getByRole('button', { name: 'Enable', exact: true })).toHaveCount(0);
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
    admin = false;
    await page.reload();
    await expect(page.getByRole('alert')).toContainText('Only instance administrators');
    await expect(address).toHaveCount(0);
    expect(requests).toBe(2);
    expect(browserEgress).toBe(0);
  });
}
