import assert from 'node:assert/strict';
import { chromium } from '@playwright/test';

// Run from the official Lore Go integration fixture, which owns the disposable
// repository, compiled frontend, test session principal and HTTP server.
const [base, repoId, revision] = process.argv.slice(2);
const browser = await chromium.launch({
  ...(process.env.SOURCELAB_TEST_CHROMIUM ? { executablePath: process.env.SOURCELAB_TEST_CHROMIUM } : {}),
});
try {
  for (const [width, theme, extension, type] of [
    [1440, 'light', 'wav', 'audio'],
    [390, 'dark', 'webm', 'video'],
  ]) {
    const page = await browser.newPage({ viewport: { width, height: 840 }, colorScheme: theme });
    const responses = [];
    page.on('response', (response) => {
      if (!response.url().includes('/media-preview?')) return;
      responses.push({
        path: new URL(response.url()).searchParams.get('path'),
        range: response.request().headers().range,
        contentRange: response.headers()['content-range'],
        status: response.status(),
      });
    });
    await page.goto(`${base}/owner/native-merge?file=asset.${extension}&revision=${revision}`);
    const open = page.getByRole('button', { name: `Open ${type} preview` });
    await open.waitFor();
    assert.equal(responses.length, 0, 'native media fetch must be deferred until requested');
    await open.click();
    const media = page.locator(type);
    await media.waitFor({ state: 'attached' });
    await page.waitForFunction((tag) => {
      const element = document.querySelector(tag);
      return element?.readyState >= 1 && element.duration > 20;
    }, type);
    const seconds = await media.evaluate(async (element) => {
      // Disable autoplay requirements via the real click above; programmatically
      // access media APIs so the check is independent of the host's control theme.
      element.muted = true;
      await element.play();
      await new Promise((resolve) => setTimeout(resolve, 150));
      if (element.paused || !element.currentTime) throw Error('media did not play');
      element.pause();
      if (!element.paused) throw Error('media did not pause');
      const seek = new Promise((resolve) => element.addEventListener('seeked', resolve, { once: true }));
      element.currentTime = 24;
      await seek;
      return element.currentTime;
    });
    assert.ok(Math.abs(seconds - 24) < 0.25, `media did not seek: ${seconds}`);
    assert.ok(responses.some((item) => item.status === 206 && item.contentRange?.startsWith('bytes ')));
    assert.ok(responses.every((item) => item.path === `asset.${extension}`));
    assert.ok(responses.some((item) => item.status === 206 && /bytes=[1-9]/.test(item.range ?? '')),
      `${type} did not make a nonzero HTTP byte-range request: ${JSON.stringify(responses)}`);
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
