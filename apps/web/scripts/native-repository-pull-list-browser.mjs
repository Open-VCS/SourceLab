import assert from 'node:assert/strict';
import { mkdir } from 'node:fs/promises';
import { join } from 'node:path';
import { chromium, expect as baseExpect } from '@playwright/test';

const expect = baseExpect.configure({ timeout: 12_000 });

// Run from TestOfficialBrowserRepositoryPullCreation using an isolated real Lore repository.
const [origin, repository, basePin, headPin] = process.argv.slice(2);
const browser = await chromium.launch({
  ...(process.env.VERSIONLAB_TEST_CHROMIUM ? { executablePath: process.env.VERSIONLAB_TEST_CHROMIUM } : {}),
  args: ['--no-sandbox'],
});
const pulls = (slug) => `${origin}/owner/${slug}?view=pulls`;
const evidence = process.env.VERSIONLAB_TEST_PR_CONTEXT_EVIDENCE;
if (evidence) await mkdir(evidence, { recursive: true });
try {
  for (const [width, colorScheme] of [[1440, 'light'], [390, 'dark']]) {
    const page = await browser.newPage({ viewport: { width, height: 850 }, colorScheme });
    const reports = [];
    const assets = [];
    const conflictResponse = basePin && page.waitForResponse((res) => res.url().endsWith('/conflicts'));
    page.on('request', (request) => {
      const url = new URL(request.url());
      if (url.pathname.endsWith('/conflicts')) reports.push(url);
      if (url.pathname.endsWith('/unreal-metadata-preview')) assets.push(url);
    });
    const panel = page.getByRole('region', { name: 'Pull requests' });
    const cta = panel.getByRole('link', { name: 'New pull request', exact: true });
    await page.goto(pulls('starter'));
    await expect(panel.getByText('Push commits to two Lore branches to open a pull request.')).toBeVisible();
    await expect(cta).toHaveCount(0);
    await expect(panel.getByRole('link', { name: 'View branches' })).toHaveAttribute('href', '/owner/starter/branches');
    await page.goto(pulls('archived'));
    await expect(page.getByText('This repository is archived.')).toBeVisible();
    await expect(cta).toHaveCount(0);
    await page.goto(pulls('disabled'));
    await expect(page.getByRole('heading', { name: 'disabled', exact: true })).toBeVisible();
    await expect(page.getByText('Pull requests are disabled for this repository.')).toBeVisible();
    await expect(cta).toHaveCount(0);
    await page.goto(pulls('native-merge'));
    await expect(cta).toBeVisible();
    if (width === 1440) await expect(panel.getByText('No pull requests in this repository.')).toBeVisible();
    assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true);
    await cta.click();
    await expect(page.getByRole('heading', { name: 'New pull request' })).toBeVisible();
    await expect(page).toHaveURL(/\/owner\/native-merge\/pulls\/new$/);
    await expect(page.getByRole('complementary', { name: 'Project' })).toBeVisible();
    await expect(page.getByLabel('Repository', { exact: true })).toHaveCount(0);
    await expect(page.getByRole('link', { name: 'Your work' })).toHaveCount(0);
    if (evidence) await page.screenshot({ path: join(evidence, `composer-${width}-${colorScheme}.png`) });
    await page.getByRole('link', { name: 'Pull requests', exact: false }).filter({ hasText: '←' }).click();
    await expect(page).toHaveURL(/\/owner\/native-merge\?view=pulls$/);
    await cta.click();
    await page.getByLabel('Source branch').selectOption({ label: 'feature' });
    await page.getByLabel('Target branch').selectOption({ label: 'main' });
    const create = page.getByRole('button', { name: 'Create pull request', exact: true });
    await create.click();
    await expect(page.locator('#pull-create-error')).toHaveText('Enter a pull request title.');
    await expect(page.getByLabel('Title')).toBeFocused();
    const title = `Review native branch from ${width}px`;
    await page.getByLabel('Title').fill(title);
    if (width === 1440) {
      const endpoint = `${origin}/api/v1/repos/${repository}/pulls`;
      const failWrite = (route) => route.request().method() === 'POST'
        ? route.fulfill({ status: 409, json: { error: 'The source branch changed. Check the branches and try again.' } })
        : route.continue();
      await page.route(endpoint, failWrite);
      await create.click();
      await expect(page.locator('#pull-create-error')).toHaveText('The source branch changed. Check the branches and try again.');
      await expect(page.getByLabel('Title')).toHaveValue(title);
      await page.unroute(endpoint, failWrite);
    }
    const result = page.waitForResponse((response) => response.request().method() === 'POST' && response.url().endsWith(`/${repository}/pulls`));
    await create.click();
    assert.equal((await result).status(), 201);
    await expect(page).toHaveURL(/\/owner\/native-merge\/pulls\/[a-f0-9-]{36}$/);
    const detailHref = new URL(page.url()).pathname;
    await expect(page.getByRole('heading', { name: title })).toBeVisible();
    await expect(page.getByRole('complementary', { name: 'Project' })).toBeVisible();
    await expect(page.getByRole('link', { name: 'Your work' })).toHaveCount(0);
    assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true);
    if (evidence) await page.screenshot({ path: join(evidence, `detail-${width}-${colorScheme}.png`) });
    const overview = page.getByRole('button', { name: 'Overview', exact: true });
    const changes = page.getByRole('button', { name: 'Changes', exact: true });
    const people = page.getByRole('complementary', { name: 'Pull request participants' });
    const description = page.getByRole('region', { name: 'Description' });
    await expect(overview).toHaveAttribute('aria-pressed', 'true');
    await expect(people).toBeVisible();
    const peopleBox = await people.boundingBox();
    const descriptionBox = await description.boundingBox();
    assert.ok(peopleBox && descriptionBox);
    if (width === 1440) assert.ok(peopleBox.x >= descriptionBox.x + descriptionBox.width);
    else assert.ok(peopleBox.y >= descriptionBox.y + descriptionBox.height);
    const conflicts = page.getByRole('region', { name: 'Lore merge conflicts' });
    if (basePin) {
      await expect(conflicts.getByText('1 conflicted file', { exact: true })).toBeVisible();
      await expect(conflicts.getByRole('list', { name: 'Conflicted files' })).toHaveText('map.uasset');
      assert.equal(reports.length, 1);
      const report = await (await conflictResponse).json();
      assert.equal(report.base_revision, basePin);
      assert.equal(report.head_revision, headPin);
      assert.equal(assets.length, 0);
    }
    const compareResponse = basePin && page.waitForResponse((res) => new URL(res.url()).pathname.endsWith('/compare'));
    await changes.click();
    await expect(changes).toHaveAttribute('aria-pressed', 'true');
    await expect(page.locator('.repository-detail > div.changes')).toContainText('feature.txt');
    if (basePin) {
      const asset = page.getByRole('region', { name: 'map.uasset', exact: true });
      await asset.scrollIntoViewIfNeeded();
      await expect(asset.getByRole('region', { name: 'Unreal graph comparison' })).toBeVisible();
      await expect(asset.getByRole('button', { name: 'Compare Unreal asset' })).toHaveCount(0);
      const compared = await (await compareResponse).json();
      assert.equal(compared.head, headPin);
      console.log('review pins', {base: basePin, compareBase: compared.base, head: headPin});
      assert.deepEqual(assets.map((url) => [url.searchParams.get('path'), url.searchParams.get('revision')]), [['map.uasset', compared.base], ['map.uasset', compared.head]]);
      await expect(conflicts.getByText('1 conflicted file', { exact: true })).toBeVisible();
      assert.equal(reports.length, 1);
    }
    await expect(people).toBeHidden();
    await overview.click();
    await expect(people).toBeVisible();
    if (basePin) {
      assert.equal(reports.length, 1);
      if (width === 390) {
        assert.equal((await page.request.post(origin + '/fixture/advance-target')).status(), 204);
        await conflicts.getByRole('button', { name: 'Recheck conflicts' }).click();
        await expect(conflicts.getByText('Conflict check is out of date', { exact: true })).toBeVisible();
        await expect(conflicts.getByRole('list', { name: 'Conflicted files' })).toHaveCount(0);
        assert.equal(reports.length, 2);
        console.log('stock Lore: both tips unchanged before target advance; recheck reported stale');
      }
    }
    await page.getByRole('link', { name: 'Pull requests', exact: false }).filter({ hasText: '←' }).click();
    await expect(panel.getByRole('link', { name: title })).toHaveAttribute('href', detailHref);
    await expect(cta).toBeVisible();
    if (width === 1440) {
      const id = detailHref.split('/').at(-1);
      await page.goto(`${origin}/owner/starter/pulls/${id}`);
      await expect(page.getByRole('alert')).toHaveText('This pull request was not found in this repository.');
      await expect(page.getByRole('heading', { name: title })).toHaveCount(0);
      await page.goto(`${origin}/dashboard/pulls/${id}`);
      await expect(page.getByRole('heading', { name: title })).toBeVisible();
    }
    console.log(`stock Lore: repository CTA creates and lists a real pull request at ${width}px ${colorScheme}`);
    await page.close();
  }
  const reader = await browser.newPage({ extraHTTPHeaders: { 'X-Fixture-Actor': 'reader' } });
  await reader.goto(pulls('native-merge'));
  await expect(reader.getByRole('link', { name: 'Review native branch from 390px' })).toBeVisible();
  await expect(reader.getByRole('link', { name: 'New pull request', exact: true })).toHaveCount(0);
  assert.equal((await reader.request.get(`${origin}/api/v1/repos/${repository}/pull-branches`)).status(), 403);
  await reader.close();
} finally {
  await browser.close();
}
