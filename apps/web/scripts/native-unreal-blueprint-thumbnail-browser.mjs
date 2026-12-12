import assert from 'node:assert/strict';
import { chromium, expect } from '@playwright/test';

// Run through TestOfficialUnrealPreviewOwnExactRevision against compiled VersionLab.
const [origin, head] = process.argv.slice(2);
const browser = await chromium.launch({
  ...(process.env.VERSIONLAB_TEST_CHROMIUM ? { executablePath: process.env.VERSIONLAB_TEST_CHROMIUM } : {}),
  args: ['--no-sandbox'],
});

try {
  for (const [width, colorScheme] of [[1440, 'light'], [390, 'dark']]) {
    const page = await browser.newPage({ viewport: { width, height: 840 }, colorScheme });
    const reads = [];
    page.on('request', (request) => {
      const url = new URL(request.url());
      if (url.pathname.endsWith('/unreal-metadata-preview')) reads.push(url);
    });
    const open = (revision, file = 'fireball.uasset') => page.goto(`${origin}/owner/native-merge?${new URLSearchParams({ revision, file })}`);
    assert.equal((await page.request.post(`${origin}/fixture/unreal?enabled=false`)).status(), 204);
    await open(head);
    await expect(page.getByRole('link', { name: 'Download original' })).toBeVisible();
    await expect(page.getByRole('region', { name: 'Blueprint preview' })).toHaveCount(0);
    assert.equal(reads.length, 0);
    assert.equal((await page.request.post(`${origin}/fixture/unreal?enabled=true`)).status(), 204);

    await open(head);
    const blueprint = page.getByRole('region', { name: 'Blueprint preview' });
    const image = blueprint.getByRole('img', { name: 'Saved thumbnail of BP_Fireball' });
    await expect(image).toBeVisible();
    await expect.poll(() => image.evaluate((element) => [element.naturalWidth, element.naturalHeight])).toEqual([256, 256]);
    assert.match(await image.getAttribute('src'), /^blob:/);
    await expect(blueprint.getByText('Saved editor thumbnail · 256 × 256')).toBeVisible();
    await expect(page.getByText('Unreal Engine 5.6.1', { exact: true })).toBeVisible();
    const graph = page.getByRole('region', { name: 'Unreal graph viewer' });
    await expect(graph).toBeVisible();
    const previewBox = await blueprint.boundingBox();
    const graphBox = await graph.boundingBox();
    assert.ok(previewBox && graphBox && previewBox.y < graphBox.y);
    assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true);
    assert.ok(reads.some((url) => url.searchParams.get('path') === 'fireball.uasset' && url.searchParams.get('revision') === head));

    const readCount = reads.length;
    await page.getByRole('button', { name: 'View file contents' }).click();
    await expect(blueprint).toHaveCount(0);
    await expect(page.getByText('Binary file cannot be displayed in the browser.', { exact: false })).toBeVisible();
    assert.equal(reads.length, readCount);

    await open(head, 'asset.uasset');
    await expect(graph).toBeVisible();
    await expect(blueprint).toHaveCount(0);
    console.log(`Blueprint saved editor thumbnail, graph retention and missing-image fallback at ${width}px ${colorScheme}`);
    await page.close();
  }
} finally {
  await browser.close();
}
