import assert from 'node:assert/strict';
import { chromium, expect } from '@playwright/test';

const [origin, head, base, id] = process.argv.slice(2);
const browser = await chromium.launch({
  ...(process.env.VERSIONLAB_TEST_CHROMIUM ? { executablePath: process.env.VERSIONLAB_TEST_CHROMIUM } : {}),
  args: ['--no-sandbox'],
});

try {
  for (const [width, colorScheme] of [[1440, 'light'], [390, 'dark']]) {
    const page = await browser.newPage({ viewport: { width, height: 850 }, colorScheme });
    const packages = [];
    page.on('request', (req) => {
      const url = new URL(req.url());
      if (url.pathname.endsWith('/unreal-metadata-preview')) packages.push(url);
    });
    await page.goto(`${origin}/dashboard/pulls/${id}`);
    const changes = page.getByRole('button', { name: 'Changes', exact: true });
    await expect(changes).toBeVisible();
    assert.equal(packages.length, 0);
    await changes.click();
    const asset = page.getByRole('region', { name: 'asset.uasset', exact: true });
    await asset.scrollIntoViewIfNeeded();
    await expect(asset.getByRole('region', { name: 'Unreal graph comparison' })).toBeVisible();
    await expect(asset.getByRole('button', { name: 'Compare Unreal asset' })).toHaveCount(0);
    assert.deepEqual(packages.map((url) => [url.searchParams.get('path'), url.searchParams.get('revision')]),
      [['asset.uasset', base], ['asset.uasset', head]]);
    const hide = asset.getByRole('button', { name: 'Hide Unreal comparison' });
    await hide.click();
    await expect(asset.getByRole('region', { name: 'Unreal graph comparison' })).toHaveCount(0);
    assert.equal(packages.length, 2);

    const tree = page.getByRole('navigation', { name: 'Changed files' });
    await tree.getByRole('link', { name: 'world.umap', exact: false }).click();
    const world = page.getByRole('region', { name: 'world.umap', exact: true });
    await expect(world.getByRole('heading', { name: 'Recorded package dependencies' })).toBeVisible();
    assert.deepEqual(packages.slice(2).map((url) => [url.searchParams.get('path'), url.searchParams.get('revision')]),
      [['world.umap', head]]);
    assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true);
    await page.getByRole('button', { name: 'Conversation', exact: true }).click();
    await expect(world).toHaveCount(0);

    const waiting = Promise.withResolvers();
    const release = Promise.withResolvers();
    const aborted = page.waitForEvent('requestfailed', { predicate: (req) => {
      const url = new URL(req.url());
      return url.pathname.endsWith('/unreal-metadata-preview') && url.searchParams.get('path') === 'asset.uasset';
    } });
    await page.route((url) => url.pathname.endsWith('/unreal-metadata-preview') && url.searchParams.get('path') === 'asset.uasset', async (route) => {
      waiting.resolve();
      await release.promise;
      await route.continue().catch(() => {});
    });
    try {
      await page.goto(`${origin}/dashboard/pulls/${id}`);
      await changes.click();
      await asset.scrollIntoViewIfNeeded();
      await expect(asset.getByRole('status')).toContainText('Reading pinned Unreal package revisions');
      await waiting.promise;
      await page.getByRole('button', { name: 'Conversation', exact: true }).click();
      assert.match((await aborted).failure()?.errorText ?? '', /aborted/i);
    } finally {
      release.resolve();
    }
    console.log(`stock Lore inline PR comparison opened the exact two Blueprint revisions and one selected added map at ${width}px ${colorScheme}`);
    await page.close();
  }
} finally {
  await browser.close();
}
