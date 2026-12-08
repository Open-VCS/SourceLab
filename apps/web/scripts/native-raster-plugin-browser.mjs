import assert from 'node:assert/strict';
import { chromium, expect } from '@playwright/test';

const [origin, base, head] = process.argv.slice(2);
const root = `${origin}/owner/native-merge`;
const browser = await chromium.launch({
  ...(process.env.SOURCELAB_TEST_CHROMIUM ? { executablePath: process.env.SOURCELAB_TEST_CHROMIUM } : {}),
  args: ['--no-sandbox'],
});

try {
  for (const [width, colorScheme] of [[1440, 'light'], [390, 'dark']]) {
    const page = await browser.newPage({ viewport: { width, height: 850 }, colorScheme });
    const previewRequests = [];
    page.on('request', (request) => {
      if (new URL(request.url()).searchParams.has('preview')) previewRequests.push(request.url());
    });
    const change = (enabled) => page.request.post(`${origin}/fixture/raster?enabled=${enabled}`);
    const set = async (enabled) => assert.equal((await change(enabled)).status(), 204);
    const fileURL = `${root}?file=texture.PNG&revision=${head}`;
    await set(false);
    const metadataOnly = page.waitForResponse((response) => {
      const url = new URL(response.url());
      return url.pathname.endsWith('/file') && url.searchParams.get('view') === 'asset-metadata';
    });
    await page.goto(fileURL);
    const payload = await (await metadataOnly).json();
    assert.equal(payload.view, 'asset-metadata');
    assert.equal(payload.revision, head);
    assert.equal(payload.path, 'texture.PNG');
    assert.equal(payload.preview_plugin, 'raster');
    assert.equal(Object.hasOwn(payload, 'content'), false);
    await expect(page.getByRole('link', { name: 'Download original' })).toBeVisible();
    await expect(page.getByRole('img', { name: 'Preview of texture.PNG' })).toHaveCount(0);
    assert.equal(previewRequests.length, 0);

    await set(true);
    await page.reload();
    const filePreview = page.getByRole('img', { name: 'Preview of texture.PNG' });
    const launch = page.getByRole('button', { name: 'Open image preview' });
    await expect(launch).toBeVisible();
    await expect(filePreview).toHaveCount(0);
    assert.equal(previewRequests.length, 0);
    await launch.click();
    await expect(filePreview).toBeVisible();
    await expect.poll(() => filePreview.evaluate((node) => [node.naturalWidth, node.naturalHeight])).toEqual([4, 3]);
    const fileRequest = previewRequests.find((entry) => new URL(entry).searchParams.get('preview') === 'image');
    assert.equal(new URL(fileRequest).searchParams.get('revision'), head);

    await page.goto(`${root}/compare?base=${base}&head=${head}&pinned=1`);
    const button = page.getByRole('button', { name: 'Compare image' });
    await button.click();
    await expect(page.getByText('3 × 2 px')).toBeVisible();
    await expect(page.getByText('4 × 3 px')).toBeVisible();
    const compared = previewRequests.filter((value) => new URL(value).searchParams.get('preview') === 'raster');
    assert.deepEqual(new Set(compared.map((value) => new URL(value).searchParams.get('revision'))), new Set([base, head]));
    await set(false);
    await page.bringToFront();
    await page.evaluate(() => document.dispatchEvent(new Event('visibilitychange')));
    await expect(button).toHaveCount(0);
    await expect(page.getByRole('region', { name: 'Image comparison' })).toHaveCount(0);
    assert.equal((await page.request.get(fileRequest)).status(), 404);
    assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true);
    console.log(`stock Lore image view, compare and disable passed ${width}px ${colorScheme}`);
    await set(true);
    await page.close();
  }
} finally {
  await browser.close();
}
