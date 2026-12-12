import assert from 'node:assert/strict';
import { chromium, expect as baseExpect } from '@playwright/test';

const [origin, id, ancestor, target, source] = process.argv.slice(2);
const expect = baseExpect.configure({ timeout: 12_000 });
const browser = await chromium.launch({
  ...(process.env.VERSIONLAB_TEST_CHROMIUM ? { executablePath: process.env.VERSIONLAB_TEST_CHROMIUM } : {}),
  args: ['--no-sandbox'],
});
try {
  for (const [width, colorScheme] of [[1440, 'light'], [390, 'dark']]) {
    const page = await browser.newPage({ viewport: { width, height: 850 }, colorScheme });
    const requests = [];
    page.on('request', (request) => {
      const url = new URL(request.url());
      if (url.pathname.endsWith('/unreal-metadata-preview')) requests.push([url.searchParams.get('path'), url.searchParams.get('revision')]);
    });
    await page.goto(`${origin}/owner/native-merge/pulls/${id}`);
    await expect(page.getByText('1 conflicted file', { exact: true })).toBeVisible();
    assert.equal(requests.length, 0);
    await page.getByRole('button', { name: 'Changes', exact: true }).click();
    const asset = page.getByRole('region', { name: 'map.uasset', exact: true });
    await asset.scrollIntoViewIfNeeded();
    await expect(asset.getByText('Merge conflict', { exact: true })).toBeVisible();
    await expect(asset.getByText('1 node has conflicting graph edits.', { exact: true })).toBeVisible();
    assert.deepEqual(requests, [['map.uasset', target], ['map.uasset', source], ['map.uasset', ancestor]]);
    const graph = asset.getByRole('region', { name: 'Unreal graph comparison' });
    await expect(graph.getByRole('region', { name: 'Target branch', exact: true })).toBeVisible();
    await expect(graph.getByRole('region', { name: 'Source branch', exact: true })).toBeVisible();
    await expect(graph.locator('[data-node-conflict=true]')).toHaveCount(2);
    await graph.getByRole('button', { name: 'Event ReceiveBeginPlay', exact: true }).click();
    const fields = graph.getByRole('region', { name: 'Conflicting fields' });
    await expect(fields).toContainText('Horizontal position');
    await expect(fields).toContainText('Common ancestor: 384');
    await expect(fields).toContainText('Target: 577');
    await expect(fields).toContainText('Source: 175');
    assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true);
    console.log(`stock Lore reported the file conflict and decoded its exact overlapping Blueprint edit at ${width}px ${colorScheme}`);
    await page.close();
  }
} finally {
  await browser.close();
}
