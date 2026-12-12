import assert from 'node:assert/strict';
import { chromium, expect } from '@playwright/test';

// Run from TestOfficialUnrealPreviewOwnExactRevision against compiled VersionLab.
const [origin, revision] = process.argv.slice(2);
const browser = await chromium.launch({
  ...(process.env.VERSIONLAB_TEST_CHROMIUM ? { executablePath: process.env.VERSIONLAB_TEST_CHROMIUM } : {}),
  args: ['--no-sandbox'],
});

try {
  for (const [width, colorScheme] of [[1440, 'light'], [390, 'dark']]) {
    const page = await browser.newPage({ viewport: { width, height: 840 }, colorScheme });
    const requests = [];
    page.on('request', (req) => {
      const url = new URL(req.url());
      if (url.pathname.endsWith('/unreal-metadata-preview') || url.pathname === '/unreal-metadata.wasm') requests.push(url);
    });
    const setPlugin = async (enabled) => {
      assert.equal((await page.request.post(`${origin}/fixture/unreal?enabled=${enabled}`)).status(), 204);
    };
    const open = (file) => page.goto(`${origin}/owner/native-merge?${new URLSearchParams({ file, revision })}`);
    const inspector = page.getByRole('region', { name: 'Unreal Engine Asset Inspector' });
    const original = page.getByRole('link', { name: 'Download original' });

    await setPlugin(false);
    await open('asset.uasset');
    await expect(original).toBeVisible();
    await expect(inspector).toHaveCount(0);
    assert.equal(requests.length, 0);

    await setPlugin(true);
    await open('asset.uasset');
    const heading = inspector.getByRole('heading', { name: 'Unreal Engine Asset Inspector' });
    await expect(heading).toBeVisible();
    const panelBox = await inspector.boundingBox();
    const headingBox = await heading.boundingBox();
    const fileBox = await page.getByRole('heading', { name: 'asset.uasset', exact: true }).boundingBox();
    assert.ok(panelBox && headingBox && fileBox);
    assert.ok(headingBox.x - panelBox.x >= 12, 'inspector content must not hug the card border');
    assert.ok(Math.abs(headingBox.x - fileBox.x) < 1, 'inspector heading should align with file heading');
    const actions = page.getByRole('group', { name: 'File actions' });
    const fileActions = [
      actions.getByRole('link', { name: 'Raw', exact: true }),
      actions.getByRole('link', { name: 'Download original' }),
      actions.getByRole('button', { name: 'View file contents' }),
    ];
    for (const action of fileActions) {
      await expect(action).toBeVisible();
      const box = await action.boundingBox();
      assert.ok(box && box.x >= fileBox.x - 1 && box.x + box.width <= panelBox.x + panelBox.width - 10,
        'actions must fit inside the inset card at either width');
    }
    await expect(inspector.getByRole('button', { name: 'Close metadata' })).toHaveCount(0);
    await expect(inspector.getByText('Object version', { exact: true })).toBeVisible();
    await expect(inspector.getByRole('button', { name: 'Inspect Unreal package', exact: true })).toHaveCount(0);
    const asset = requests.filter((url) => url.pathname.endsWith('/unreal-metadata-preview'));
    assert.equal(asset.length, 1);
    assert.equal(asset[0].searchParams.get('path'), 'asset.uasset');
    assert.equal(asset[0].searchParams.get('revision'), revision);
    assert.equal(requests.filter((url) => url.pathname === '/unreal-metadata.wasm').length, 1);
    const downloadURL = new URL(await original.getAttribute('href'), origin);
    assert.equal(downloadURL.searchParams.get('revision'), revision);
    assert.equal(downloadURL.searchParams.get('download'), '1');
    assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true);

    await actions.getByRole('button', { name: 'View file contents' }).click();
    await expect(page.getByText('Binary file cannot be displayed in the browser.')).toBeVisible();
    await expect(inspector).toHaveCount(0);
    assert.equal(requests.filter((url) => url.searchParams.get('path') === 'asset.uasset').length, 1);
    await expect(original).toBeVisible();

    await open('large.umap');
    await expect(inspector.getByText('This Unreal package exceeds the 4 MiB metadata preview limit.')).toBeVisible();
    assert.equal(requests.filter((url) => url.searchParams.get('path') === 'large.umap').length, 0);
    await expect(original).toBeVisible();

    await open('wrong.uasset');
    await expect(inspector.getByRole('status')).toContainText('Could not inspect this editor package');
    await expect(inspector.getByRole('button', { name: 'Retry inspection' })).toBeVisible();
    await expect(original).toBeVisible();
    console.log(`stock Lore automatic Unreal inspector and preview fallbacks at ${width}px ${colorScheme}`);
    await page.close();
  }
} finally {
  await browser.close();
}
