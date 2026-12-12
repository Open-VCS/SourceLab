// Used by the official Lore integration fixture. Both files and the compare
// result come from VersionLab; only test identity is injected by the fixture.
import assert from 'node:assert/strict';
import { chromium, expect } from '@playwright/test';

const [, , origin, repository, base, head, video] = process.argv;
const path = '/owner/native-merge/compare';
const browser = await chromium.launch({ args: ['--autoplay-policy=no-user-gesture-required'] });
try {
  for (const [width, colorScheme] of [[390, 'dark'], [1440, 'light']]) {
    const context = await browser.newContext({ viewport: { width, height: 900 }, colorScheme });
    const page = await context.newPage();
    const pins = new Set();
    page.on('response', (response) => {
      const url = new URL(response.url());
      if (url.pathname !== `/api/v1/repos/${repository}/media-preview` || response.ok()) return;
      console.warn(`Media response ${response.status()} for ${url.searchParams.get('path')} revision ${url.searchParams.get('revision')?.slice(0, 12)}`);
    });
    page.on('request', (request) => {
      const url = new URL(request.url());
      if (url.pathname !== `/api/v1/repos/${repository}/media-preview`) return;
      assert.equal(url.origin, origin);
      const file = url.searchParams.get('path');
      assert.ok(file === 'asset.wav' || (video === 'webm' && file === 'asset.webm'));
      pins.add(url.searchParams.get('revision'));
    });
    await page.goto(`${origin}${path}?${new URLSearchParams({ pinned: '1', base, head })}`);
    const change = page.getByRole('region', { name: 'asset.wav', exact: true });
    await expect(change.getByRole('button', { name: 'Compare media' })).toBeVisible({ timeout: 30_000 });
    assert.equal(pins.size, 0);
    await change.getByRole('button', { name: 'Compare media' }).click();
    const viewer = change.getByRole('region', { name: 'Media comparison' });
    await expect(viewer.getByRole('link', { name: 'Download before' })).toHaveAttribute('href', new RegExp(`revision=${base}&download=1$`));
    await expect(viewer.getByRole('link', { name: 'Download after' })).toHaveAttribute('href', new RegExp(`revision=${head}&download=1$`));
    assert.equal(pins.size, 0);
    await viewer.getByRole('button', { name: 'Load before audio' }).click();
    await expect(viewer.getByText('30.00 s')).toBeVisible({ timeout: 30_000 });
    assert.deepEqual([...pins], [base]);
    await viewer.getByRole('button', { name: 'Load after audio' }).click();
    await expect(viewer.getByText('12.00 s')).toBeVisible({ timeout: 30_000 });
    assert.deepEqual([...pins].sort(), [base, head].sort());

    const a = viewer.locator('audio[aria-label="Before audio"]');
    const b = viewer.locator('audio[aria-label="After audio"]');
    await a.evaluate((player) => { player.currentTime = 2.5; });
    await viewer.getByRole('button', { name: 'Match Before time in After' }).click();
    await expect(viewer.getByRole('status')).toHaveText('After moved to 2.50 seconds.');
    await expect.poll(() => b.evaluate((player) => player.currentTime)).toBeCloseTo(2.5, 1);
    await a.evaluate((player) => player.play());
    await expect.poll(() => a.evaluate((player) => player.paused)).toBe(false);
    await b.evaluate((player) => player.play());
    await expect.poll(() => a.evaluate((player) => player.paused)).toBe(true);
    assert.equal(await page.evaluate(() => document.documentElement.scrollWidth), width);
    const playing = await b.elementHandle();
    assert.equal((await page.request.post(`${origin}/fixture/media?enabled=false`)).status(), 204);
    await page.evaluate(() => document.dispatchEvent(new Event('visibilitychange')));
    await expect(change.getByText('Binary file changed; no textual diff.')).toBeVisible({ timeout: 15_000 });
    await expect(change.locator('audio')).toHaveCount(0);
    assert.equal(await playing.evaluate((player) => player.paused), true);
    assert.equal((await page.request.post(`${origin}/fixture/media?enabled=true`)).status(), 204);
    await page.evaluate(() => document.dispatchEvent(new Event('visibilitychange')));
    await expect(change.getByRole('button', { name: 'Compare media' })).toBeVisible({ timeout: 15_000 });
    if (video === 'webm') {
      pins.clear();
      const change = page.getByRole('region', { name: 'asset.webm', exact: true });
      await change.getByRole('button', { name: 'Compare media' }).click();
      assert.equal(pins.size, 0);
      const viewer = change.getByRole('region', { name: 'Media comparison' });
      await viewer.getByRole('button', { name: 'Load before video' }).click();
      await expect(viewer.getByText('160 × 120 px')).toBeVisible({ timeout: 30_000 });
      assert.deepEqual([...pins], [base]);
      await viewer.getByRole('button', { name: 'Load after video' }).click();
      await expect(viewer.getByText('256 × 144 px')).toBeVisible({ timeout: 30_000 });
      assert.deepEqual([...pins].sort(), [base, head].sort());
      assert.equal(await page.evaluate(() => document.documentElement.scrollWidth), width);
      console.log(`VersionLab stock Lore WebM comparison: ${width}px, ${colorScheme} passed`);
    }
    await context.close();
    console.log(`VersionLab stock Lore WAV comparison: ${width}px, ${colorScheme} passed`);
  }
} finally {
  await browser.close();
}
