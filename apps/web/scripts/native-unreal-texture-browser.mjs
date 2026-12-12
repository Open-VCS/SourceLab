import assert from 'node:assert/strict';
import { chromium, expect } from '@playwright/test';

// Run through TestOfficialUnrealPreviewOwnExactRevision against compiled VersionLab.
const [origin, head, earlier] = process.argv.slice(2);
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
    const open = (revision, file = 'texture.uasset') => page.goto(`${origin}/owner/native-merge?${new URLSearchParams({ revision, file })}`);
    assert.equal((await page.request.post(`${origin}/fixture/unreal?enabled=false`)).status(), 204);
    await open(head);
    await expect(page.getByRole('link', { name: 'Download original' })).toBeVisible();
    await expect(page.getByRole('region', { name: 'Texture preview' })).toHaveCount(0);
    assert.equal(reads.length, 0);
    assert.equal((await page.request.post(`${origin}/fixture/unreal?enabled=true`)).status(), 204);

    for (const [revision, version, file, name, edge, format] of [[head, '5.6.1', 'texture56.uasset', 'T_FlameMask', 1024, 'DXT1'], [head, '5.8.2', 'texture.uasset', 'T_Brush_Hard', 512, undefined], [earlier, '5.7.1', 'texture.uasset', 'T_Brush_Hard', 512, 'BC4']]) {
      await open(revision, file);
      const start = page.getByRole('button', { name: 'Inspect Unreal package' });
      if (await start.isVisible()) await start.click();
      const texture = page.getByRole('region', { name: 'Texture preview' });
      const image = texture.getByRole('img', { name: `Saved thumbnail of ${name}` });
      await expect(image).toBeVisible();
      await expect.poll(() => image.evaluate((element) => [element.naturalWidth, element.naturalHeight])).toEqual([256, 256]);
      assert.match(await image.getAttribute('src'), /^blob:/);
      await expect(texture.getByText('Saved editor thumbnail · 256 × 256')).toBeVisible();
      await expect(texture.getByText(`${edge} × ${edge}`)).toBeVisible();
      await expect(page.getByText(`Unreal Engine ${version}`, { exact: true })).toBeVisible();
      if (format) await expect(texture.getByText(format, { exact: true })).toBeVisible();
      assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true);
      assert.ok(reads.some((url) => url.searchParams.get('path') === file && url.searchParams.get('revision') === revision));
    }
    console.log(`Texture2D thumbnail, source dimensions and exact Lore revisions at ${width}px ${colorScheme}`);
    await page.close();
  }
} finally {
  await browser.close();
}
