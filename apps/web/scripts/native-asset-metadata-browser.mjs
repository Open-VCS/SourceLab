import assert from 'node:assert/strict';
import { createHash } from 'node:crypto';
import { chromium, expect } from '@playwright/test';

const [origin, pin, json] = process.argv.slice(2);
const fixtures = JSON.parse(json);
const root = `${origin}/owner/native-merge`;
const browser = await chromium.launch({
  ...(process.env.VERSIONLAB_TEST_CHROMIUM ? { executablePath: process.env.VERSIONLAB_TEST_CHROMIUM } : {}),
  args: ['--no-sandbox'],
});
try {
  for (const [width, colorScheme] of [[1440, 'light'], [390, 'dark']]) {
    const page = await browser.newPage({ viewport: { width, height: 840 }, colorScheme, acceptDownloads: true });
    const requests = [];
    page.on('request', (request) => requests.push(new URL(request.url())));
    const writes = async (path) => {
      const response = await page.request.get(`${origin}/fixture/writes?${new URLSearchParams({ path })}`);
      assert.ok(response.ok());
      return (await response.json()).writes;
    };
    for (const [path, { size, sha }] of Object.entries(fixtures)) {
      const before = await writes(path);
      const offset = requests.length;
      const metadata = page.waitForResponse((res) => {
        const u = new URL(res.url());
        return u.pathname.endsWith('/file') && u.searchParams.get('path') === path && u.searchParams.get('view') === 'asset-metadata';
      });
      const catalog = page.waitForResponse((res) => new URL(res.url()).pathname === '/api/v1/preview-plugins');
      await page.goto(`${root}?${new URLSearchParams({ file: path, revision: pin })}`);
      assert.ok((await catalog).ok());
      const payload = await (await metadata).json();
      assert.equal(payload.view, 'asset-metadata');
      assert.equal(payload.size, size);
      assert.equal(payload.revision, pin);
      const download = page.getByRole('link', { name: 'Download original' });
      await expect(download).toBeVisible();
      const raw = page.getByRole('link', { name: 'Raw', exact: true });
      await expect(raw).toBeVisible();
      await expect(page.getByRole('button', { name: 'View file contents', exact: true })).toBeVisible();
      await expect(page.getByRole('heading', { name: path.split('/').at(-1), exact: true })).toBeVisible();
      assert.equal(await writes(path), before);
      assert.equal(requests.slice(offset).filter((u) => u.pathname === '/api/v1/preview-plugins').length, 1);
      assert.equal(requests.slice(offset).filter((u) => u.searchParams.has('preview') ||
        /\/(?:raw|glb-preview|media-preview)$/.test(u.pathname) || u.pathname === '/isolated-glb.html').length, 0);
      const rawURL = new URL(await raw.getAttribute('href'), origin);
      assert.equal(rawURL.searchParams.get('revision'), pin);
      assert.equal(rawURL.searchParams.get('path'), path);
      const pending = page.waitForEvent('download');
      await download.click();
      const started = await pending;
      const hash = createHash('sha256');
      for await (const bytes of await started.createReadStream()) hash.update(bytes);
      assert.equal(hash.digest('hex'), sha);
      await expect.poll(() => writes(path)).toBeGreaterThan(before);
    }

    await page.goto(root);
    const geometry = page.getByRole('button', { name: 'geometry.glb', exact: true });
    await geometry.waitFor();
    const before = await writes('geometry.glb');
    const selected = page.waitForResponse((res) => {
      const u = new URL(res.url());
      return u.pathname.endsWith('/file') && u.searchParams.get('path') === 'geometry.glb' &&
        u.searchParams.get('view') === 'asset-metadata';
    });
    await geometry.click();
    assert.match((await (await selected).json()).revision, /^[a-f0-9]{64}$/i);
    assert.equal(await writes('geometry.glb'), before);
    assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true);
    console.log(`stock Lore: ${Object.keys(fixtures).length} zero-write pinned file views, one catalog request each, exact downloads and verified tree-row handoff at ${width}px ${colorScheme}`);
    await page.close();
  }
} finally {
  await browser.close();
}
