import assert from 'node:assert/strict';
import { createHash } from 'node:crypto';
import { chromium } from '@playwright/test';

const [base, first, second] = process.argv.slice(2);
const browser = await chromium.launch({
  ...(process.env.SOURCELAB_TEST_CHROMIUM ? { executablePath: process.env.SOURCELAB_TEST_CHROMIUM } : {}),
});
const digest = async (page, canvas) => {
  await canvas.evaluate((el) => el.blur());
  const position = await canvas.boundingBox();
  assert.ok(position);
  const viewport = page.viewportSize();
  const x = Math.max(0, position.x);
  const y = Math.max(0, position.y);
  const width = Math.min(viewport.width - x, position.width + position.x - x);
  const height = Math.min(viewport.height - y, position.height + position.y - y);
  assert.ok(width > 100 && height > 100, 'canvas is in the viewport');
  const image = await page.screenshot({ clip: { x, y, width, height } });
  return createHash('sha256').update(image).digest('hex');
};
const framePath = '/isolated-glb.html';
try {
  const draws = [];
  for (const [width, scheme, pin, faceCount] of [[1440, 'light', first, 1], [390, 'dark', second, 2]]) {
    const page = await browser.newPage({ viewport: { width, height: 840 }, colorScheme: scheme, hasTouch: width < 500 });
    const seen = [];
    page.on('request', (r) => seen.push(r.url()));
    await page.goto(`${base}/owner/native-merge?file=geometry.glb&revision=${pin}`);
    const launch = page.getByRole('button', { name: 'Open 3D preview' });
    await launch.waitFor();
    assert.equal(seen.filter((value) => value.includes('glb-preview?') || value.includes(framePath)).length, 0);
    await launch.click();
    await page.getByText('Geometry ready.', { exact: false }).waitFor();
    const frameSelector = 'iframe[title="Isolated 3D geometry viewer"]';
    await page.locator(frameSelector).scrollIntoViewIfNeeded();
    const frame = page.frameLocator(frameSelector);
    const canvas = frame.locator('canvas');
    await canvas.waitFor();
    const reset = frame.getByRole('button', { name: 'Reset' });
    await reset.waitFor();
    await frame.locator(`canvas[data-triangles="${faceCount}"]`).waitFor();
    const initialCamera = await canvas.getAttribute('data-camera');
    assert.ok(initialCamera);
    const initial = await digest(page, canvas);
    assert.ok(await frame.getByRole('navigation', { name: 'Geometry view controls' }).isVisible());
    draws.push(initial);
    await canvas.press('ArrowLeft');
    await frame.locator(`canvas[data-camera]:not([data-camera="${initialCamera}"])`).waitFor();
    const rotatedCamera = await canvas.getAttribute('data-camera');
    if (width < 500) {
      await frame.getByRole('button', { name: 'Zoom in' }).tap();
      await frame.locator(`canvas[data-camera]:not([data-camera="${rotatedCamera}"])`).waitFor();
      const zoomedCamera = await canvas.getAttribute('data-camera');
      const distance = (camera) => Math.hypot(...camera.split(',').map(Number));
      assert.ok(distance(zoomedCamera) < distance(rotatedCamera), 'Zoom in must bring the model closer');
    }
    await reset.click();
    await frame.locator(`canvas[data-camera="${initialCamera}"]`).waitFor();
    assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), true);
    const pinned = seen.find((value) => value.includes('glb-preview?'));
    assert.equal(new URL(pinned).searchParams.get('revision'), pin);
    const download = new URL(await page.getByRole('link', { name: 'Download original' }).getAttribute('href'), base);
    assert.equal(download.searchParams.get('revision'), pin);
    assert.equal(download.searchParams.get('download'), '1');
    await page.getByRole('button', { name: 'Close 3D preview' }).click();
    assert.equal(await page.locator('iframe').count(), 0);
    console.log(`rendered ${width}px ${scheme}, pinned ${pin}, canvas checksum ${initial}`);
    await page.close();
  }
  assert.notEqual(draws[0], draws[1]);
  const page = await browser.newPage();
  const probes = [];
  page.on('request', (r) => { if (r.url().endsWith('/inert.txt')) probes.push(r.url()); });
  await page.goto(`${base}/owner/native-merge?file=network.glb&revision=${second}`);
  await page.getByRole('button', { name: 'Open 3D preview' }).click();
  await page.getByText('This model is not supported.', { exact: false }).waitFor();
  assert.deepEqual(probes, [], 'URI-bearing assets must not initiate a network request');
  await page.close();
} finally {
  await browser.close();
}
