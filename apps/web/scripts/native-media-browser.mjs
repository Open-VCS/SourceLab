import assert from 'node:assert/strict';
import { chromium, expect } from '@playwright/test';

// Run from the official Lore Go integration fixture, which owns the disposable
// repository, compiled frontend, test session principal and HTTP server.
const [base, repoId, revision] = process.argv.slice(2);
const browser = await chromium.launch({
  ...(process.env.VERSIONLAB_TEST_CHROMIUM ? { executablePath: process.env.VERSIONLAB_TEST_CHROMIUM } : {}),
});
try {
  for (const [width, theme, extension, type] of [
    [1440, 'light', 'wav', 'audio'],
    [1440, 'light', 'webm', 'video'],
    [390, 'dark', 'webm', 'video'],
  ]) {
    const page = await browser.newPage({ viewport: { width, height: 840 }, colorScheme: theme });
    const responses = [];
    page.on('response', (response) => {
      if (!response.url().includes('/media-preview?')) return;
      responses.push({
        path: new URL(response.url()).searchParams.get('path'),
        pin: new URL(response.url()).searchParams.get('revision'),
        range: response.request().headers().range,
        contentRange: response.headers()['content-range'],
        status: response.status(),
      });
    });
    await page.goto(`${base}/owner/native-merge?file=asset.${extension}&revision=${revision}`);
    const open = page.getByRole('button', { name: `Open ${type} preview` });
    const media = page.locator(type);
    if (type === 'audio') {
      await open.waitFor();
      assert.equal(responses.length, 0, 'audio remains deferred until requested');
      await open.click();
    } else {
      await expect(media).toBeVisible();
      await expect(open).toHaveCount(0);
    }
    await page.waitForFunction((tag) => {
      const element = document.querySelector(tag);
      return element?.readyState >= 1 && element.duration > 20;
    }, type);
    assert.deepEqual(await media.evaluate((element) => ({
      autoplay: element.autoplay, controls: element.controls, paused: element.paused, time: element.currentTime,
    })), { autoplay: false, controls: true, paused: true, time: 0 });
    await media.evaluate(async (element) => {
      // Playback here is an explicit test action after verifying the initial paused state.
      element.muted = true;
      await element.play();
    });
    await page.waitForFunction((tag) => {
      const element = document.querySelector(tag);
      return element && !element.paused && element.currentTime > 0.04;
    }, type, { timeout: 10000 });
    await media.evaluate((element) => {
      element.pause();
      if (!element.paused) throw Error('media did not pause');
      element.currentTime = 24;
    });
    await page.waitForFunction((tag) => {
      const element = document.querySelector(tag);
      return element && !element.seeking && Math.abs(element.currentTime - 24) < 0.25;
    }, type, { timeout: 10000 });
    const seconds = await media.evaluate((element) => element.currentTime);
    assert.ok(Math.abs(seconds - 24) < 0.25, `media did not seek: ${seconds}`);
    assert.ok(responses.some((item) => item.status === 206 && item.contentRange?.startsWith('bytes ')));
    assert.ok(responses.every((item) => item.path === `asset.${extension}` && item.pin === revision));
    // Chromium may buffer the entire small fixture before seeking. Verify a
    // nonzero range explicitly rather than requiring another player request.
    const rangeURL = new URL(await media.getAttribute('src'), base);
    const range = await page.request.get(rangeURL.href, { headers: { Range: 'bytes=17-32' } });
    assert.equal(range.status(), 206);
    assert.match(range.headers()['content-range'] ?? '', /^bytes 17-32\//);
    assert.equal((await range.body()).byteLength, 16);
    assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), true);
    const download = page.getByRole('link', { name: 'Download original' });
    const href = new URL(await download.getAttribute('href'), base);
    assert.equal(href.pathname, `/api/v1/repos/${repoId}/raw`);
    assert.equal(href.searchParams.get('download'), '1');
    assert.equal(href.searchParams.get('revision'), revision);
    console.log(`${type} ${width}px ${theme}, play/pause/seek at ${seconds}s, real native HTTP: ${JSON.stringify(responses)}`);
    await page.close();
  }
} finally {
  await browser.close();
}
