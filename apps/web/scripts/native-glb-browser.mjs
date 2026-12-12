import assert from 'node:assert/strict';
import { createHash } from 'node:crypto';
import { chromium, expect } from '@playwright/test';

const [base, first, second, comparisonHead] = process.argv.slice(2);
const browser = await chromium.launch({
  ...(process.env.VERSIONLAB_TEST_CHROMIUM ? { executablePath: process.env.VERSIONLAB_TEST_CHROMIUM } : {}),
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
  for (const [width, colorScheme] of [[390, 'dark'], [1440, 'light']]) {
    if (!comparisonHead) break;
    const page = await browser.newPage({ viewport: { width, height: 900 }, colorScheme });
    const received = [];
    page.on('request', (request) => {
      const url = new URL(request.url());
      if (url.pathname.endsWith('/glb-preview')) received.push(url);
    });
    await page.goto(`${base}/owner/native-merge/compare?${new URLSearchParams({ base: first, head: comparisonHead, pinned: '1' })}`);
    const change = page.getByRole('region', { name: 'geometry.glb', exact: true });
    await change.getByRole('button', { name: 'Compare 3D geometry' }).click();
    const view = change.getByRole('region', { name: '3D geometry comparison' });
    assert.equal(received.length, 0);
    await view.getByRole('button', { name: 'Open before 3D preview' }).click();
    const before = view.frameLocator('iframe[title="Before isolated 3D geometry viewer"]');
    await expect(before.locator('canvas[data-triangles="1"]')).toBeVisible({ timeout: 30_000 });
    assert.deepEqual(received.map((url) => url.searchParams.get('revision')), [first]);
    await view.getByRole('button', { name: 'Open after 3D preview' }).click();
    const after = view.frameLocator('iframe[title="After isolated 3D geometry viewer"]');
    await expect(after.locator('canvas[data-triangles="2"]')).toBeVisible({ timeout: 30_000 });
    assert.deepEqual(received.map((url) => [url.searchParams.get('path'), url.searchParams.get('revision')]), [
      ['geometry.glb', first], ['geometry.glb', comparisonHead],
    ]);
    await expect(view.getByText('2 × 2 × 0')).toBeVisible();
    await expect(view.getByText('3 × 2 × 0')).toBeVisible();
    await expect(view.getByRole('link', { name: 'Download before' })).toHaveAttribute('href', new RegExp(`revision=${first}&download=1$`));
    await expect(view.getByRole('link', { name: 'Download after' })).toHaveAttribute('href', new RegExp(`revision=${comparisonHead}&download=1$`));

    const oldCamera = await before.locator('canvas').getAttribute('data-camera');
    await before.locator('canvas').press('ArrowLeft');
    await expect(before.locator('canvas')).not.toHaveAttribute('data-camera', oldCamera);
    const rotated = await before.locator('canvas').getAttribute('data-camera');
    await view.getByRole('button', { name: 'Match After to Before viewpoint' }).click();
    await expect(after.locator('canvas')).toHaveAttribute('data-camera', rotated);
    assert.equal(await page.evaluate(() => document.documentElement.scrollWidth), width);
    assert.equal((await page.request.post(`${base}/fixture/glb?enabled=false`)).status(), 204);
    await page.evaluate(() => document.dispatchEvent(new Event('visibilitychange')));
    await expect(change.getByText('Binary file changed; no textual diff.')).toBeVisible();
    await expect(change.locator('iframe')).toHaveCount(0);
    assert.equal((await page.request.post(`${base}/fixture/glb?enabled=true`)).status(), 204);
    await page.close();
    console.log(`Stock Lore GLB comparison, matched viewpoints, live teardown: ${width}px ${colorScheme} passed`);
  }
  for (const [width, colorScheme] of [[390, 'dark'], [1440, 'light']]) {
    const page = await browser.newPage({ viewport: { width, height: 900 }, colorScheme });
    const fetched = [];
    page.on('request', (request) => {
      const url = new URL(request.url());
      if (url.pathname.endsWith('/glb-preview')) fetched.push(url);
    });
    await page.goto(`${base}/owner/native-merge?file=geometry.gltf&revision=${second}`);
    const launch = page.getByRole('button', { name: 'Open 3D preview' });
    await expect(launch).toBeVisible();
    assert.equal(fetched.length, 0);
    assert.equal(await page.locator('iframe').count(), 0);
    await launch.click();
    const frame = page.frameLocator('iframe[title="Isolated 3D geometry viewer"]');
    await expect(frame.locator('canvas[data-triangles="2"]')).toBeVisible({ timeout: 30_000 });
    assert.deepEqual(fetched.map((u) => [u.searchParams.get('path'), u.searchParams.get('revision')]), [
      ['geometry.gltf', second],
    ]);
    assert.equal(await page.evaluate(() => document.documentElement.scrollWidth), width);
    await expect(page.getByRole('link', { name: 'Download original' })).toHaveAttribute('href', new RegExp(`path=geometry.gltf&revision=${second}&download=1$`));
    await page.getByRole('button', { name: 'Close 3D preview' }).click();
    await expect(page.locator('iframe')).toHaveCount(0);
    await page.close();
    console.log(`Self-contained static glTF with stock Lore: ${width}px ${colorScheme} passed`);
  }
  for (const [width, colorScheme] of [[390, 'dark'], [1440, 'light']]) {
    const page = await browser.newPage({ viewport: { width, height: 900 }, colorScheme });
    const fetched = [];
    page.on('request', (request) => {
      const url = new URL(request.url());
      if (url.pathname.endsWith('/glb-preview')) fetched.push(url);
    });
    await page.goto(`${base}/owner/native-merge?file=geometry.obj&revision=${second}`);
    const launch = page.getByRole('button', { name: 'Open 3D preview' });
    await expect(launch).toBeVisible();
    assert.equal(fetched.length, 0);
    await expect(page.locator('iframe')).toHaveCount(0);
    await launch.click();
    const frame = page.frameLocator('iframe[title="Isolated 3D geometry viewer"]');
    await expect(frame.locator('canvas[data-triangles="2"]')).toBeVisible({ timeout: 30_000 });
    assert.deepEqual(fetched.map((u) => [u.searchParams.get('path'), u.searchParams.get('revision')]), [
      ['geometry.obj', second],
    ]);
    assert.equal(await page.evaluate(() => document.documentElement.scrollWidth), width);
    await expect(page.getByRole('link', { name: 'Download original' })).toHaveAttribute('href', new RegExp(`path=geometry.obj&revision=${second}&download=1$`));
    assert.equal((await page.request.post(`${base}/fixture/glb?enabled=false`)).status(), 204);
    await page.evaluate(() => document.dispatchEvent(new Event('visibilitychange')));
    await expect(page.locator('iframe')).toHaveCount(0);
    await expect(launch).toHaveCount(0);
    assert.equal((await page.request.post(`${base}/fixture/glb?enabled=true`)).status(), 204);
    await page.close();
    console.log(`Geometry-only OBJ with stock Lore and live disable: ${width}px ${colorScheme} passed`);
  }
  const page = await browser.newPage();
  const probes = [];
  page.on('request', (r) => { if (r.url().endsWith('/inert.txt')) probes.push(r.url()); });
  await page.goto(`${base}/owner/native-merge?file=network.glb&revision=${second}`);
  await page.getByRole('button', { name: 'Open 3D preview' }).click();
  await page.getByText('This model is not supported.', { exact: false }).waitFor();
  assert.deepEqual(probes, [], 'URI-bearing assets must not initiate a network request');
  await page.goto(`${base}/owner/native-merge?file=external.gltf&revision=${second}`);
  await page.getByRole('button', { name: 'Open 3D preview' }).click();
  await expect(page.getByText('This model is not supported.', { exact: false })).toBeVisible({ timeout: 30_000 });
  assert.deepEqual(probes, [], 'an external glTF buffer must not be fetched');
  await page.goto(`${base}/owner/native-merge?file=external.obj&revision=${second}`);
  await page.getByRole('button', { name: 'Open 3D preview' }).click();
  await expect(page.getByText('This model is not supported.', { exact: false })).toBeVisible({ timeout: 30_000 });
  assert.deepEqual(probes, [], 'an OBJ material library must not be fetched');
  await page.close();
} finally {
  await browser.close();
}
