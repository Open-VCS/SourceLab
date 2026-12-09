import assert from 'node:assert/strict';
import { chromium, expect } from '@playwright/test';

const [, , origin, pin, key, envelope] = process.argv;
const browser = await chromium.launch();
try {
  for (const [width, colorScheme] of [[390, 'dark'], [1440, 'light']]) {
    const context = await browser.newContext({ viewport: { width, height: 900 }, colorScheme });
    await context.addCookies([
      { name: 'sourcelab_session', value: process.env.SL_FIXTURE_SESSION, url: origin, httpOnly: true },
      { name: 'sourcelab_csrf', value: process.env.SL_FIXTURE_CSRF, url: origin },
    ]);
    const admin = await context.newPage();
    const identity = await admin.request.get(`${origin}/api/v1/auth/me`);
    assert.equal(identity.status(), 200, 'the disposable test session must authenticate');
    assert.equal((await identity.json()).user.is_admin, true);
    await admin.goto(`${origin}/admin/settings`);
    if (width < 850) await admin.getByLabel('Configuration section', { exact: true }).selectOption('preview_plugins');
    else await admin.getByRole('button', { name: /^Plugins/ }).click();
    await admin.getByRole('link', { name: 'Browse signed preview packages' }).click();
    await expect(admin.getByRole('heading', { name: 'Preview package catalog' })).toBeVisible();
    await admin.getByLabel('Signed package JSON').fill(envelope);
    await admin.getByRole('button', { name: 'Verify and import' }).click();
    await expect(admin.getByRole('alert')).toContainText('publisher key must be trusted');

    await admin.getByLabel('Publisher name').fill('Fixture studio');
    await admin.getByLabel(/Ed25519 public key/).fill(key);
    await admin.getByRole('button', { name: 'Trust publisher', exact: true }).click();
    await expect(admin.getByText('Fixture studio', { exact: true })).toBeVisible();
    await admin.getByRole('button', { name: 'Verify and import' }).click();
    const card = admin.getByRole('region', { name: 'Packages' }).getByRole('article');
    await expect(card.getByText('Available')).toBeVisible();
    await admin.getByLabel('Search packages').fill('no match');
    await expect(card).toHaveCount(0);
    await admin.getByLabel('Search packages').fill('wikinote');
    await expect(card).toHaveCount(1);
    await card.getByRole('button', { name: 'Install', exact: true }).click();
    await expect(card.getByText('Installed · Disabled')).toBeVisible();

    const repo = await context.newPage();
    const path = new URL('/owner/native-merge', origin);
    path.search = new URLSearchParams({ file: 'world.wikinote', revision: pin }).toString();
    await repo.goto(path.href);
    const source = repo.locator('.code-view');
    await expect(source).toContainText('# Studio scene notes', { timeout: 30_000 });
    await expect(repo.getByRole('button', { name: 'Preview', exact: true })).toHaveCount(0);
    await card.getByRole('button', { name: 'Enable', exact: true }).click();
    await expect(card.getByText('Enabled', { exact: true })).toBeVisible();

    const refreshRepo = async () => {
      await repo.bringToFront();
      const refreshed = repo.waitForResponse('**/api/v1/preview-plugins');
      await repo.evaluate(() => document.dispatchEvent(new Event('visibilitychange')));
      await refreshed;
    };
    await refreshRepo();
    const preview = repo.getByRole('button', { name: 'Preview', exact: true });
    await expect(preview).toBeVisible();
    // A newly enabled package does not automatically parse an open file.
    await expect(source).toContainText('# Studio scene notes');
    await preview.click();
    await expect(repo.getByRole('heading', { name: 'Studio scene notes' })).toBeVisible();
    await expect(repo.getByText('Late lighting pass.', { exact: true })).toBeVisible();
    assert.equal(await repo.evaluate(() => globalThis.unsafeProfileScript), undefined);
    assert.equal(await repo.evaluate(() => document.documentElement.scrollWidth), width);
    assert.equal(await admin.evaluate(() => document.documentElement.scrollWidth), width);

    await admin.getByRole('button', { name: 'Revoke trust…' }).click();
    await admin.getByRole('button', { name: 'Revoke and disable its packages' }).click();
    await expect(card.getByText('Installed · Disabled')).toBeVisible();
    await expect(card.getByText(/Publisher trust was revoked/)).toBeVisible();
    await refreshRepo();
    await expect(preview).toHaveCount(0);
    await expect(source).toContainText('# Studio scene notes');

    await card.getByRole('button', { name: 'Uninstall' }).click();
    await expect(card.getByRole('button', { name: 'Remove from catalog…' })).toBeVisible();
    await card.getByRole('button', { name: 'Remove from catalog…' }).click();
    await card.getByRole('button', { name: 'Remove package', exact: true }).click();
    await expect(admin.getByText('No packages imported yet.')).toBeVisible();
    await admin.getByRole('button', { name: 'Remove revoked key…' }).click();
    await admin.getByRole('button', { name: 'Remove publisher record' }).click();
    await expect(admin.getByText('No trusted publishers yet.')).toBeVisible();
    await context.close();
    console.log(`Signed preview package, real SourceLab and stock Lore: ${width}px ${colorScheme} passed`);
  }
} finally {
  await browser.close();
}
