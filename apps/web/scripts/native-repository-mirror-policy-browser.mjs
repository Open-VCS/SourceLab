import assert from 'node:assert/strict';
import { chromium, expect } from '@playwright/test';

const [origin, repo, team, job] = process.argv.slice(2);
const browser = await chromium.launch({
  executablePath: process.env.SOURCELAB_TEST_CHROMIUM,
  args: ['--no-sandbox', '--disable-dev-shm-usage', '--mute-audio'],
});
const base = `${origin}/api/v1/repos/${repo}/mirrors`;
const teamPolicy = `${origin}/api/v1/teams/${team}/mirroring-policy`;
try {
  for (const [width, colorScheme] of [[1440, 'light'], [390, 'dark']]) {
    const page = await browser.newPage({ viewport: { width, height: 844 }, colorScheme });
    const errors = [];
    page.on('pageerror', (error) => errors.push(error.message));
    await page.goto(`${origin}/owner/native-merge/settings/mirrors`);
    const policy = page.getByRole('region', { name: 'Managed mirroring policy', exact: true });
    const choice = policy.getByRole('combobox', { name: 'Repository mirroring policy' });
    const save = policy.getByRole('button', { name: 'Save mirroring policy' });
    const sync = page.getByRole('button', { name: 'Sync now' });
    await expect(choice).toHaveValue('inherit');
    await expect(sync).toBeVisible();
    await choice.selectOption('paused');
    await save.click();
    await expect(policy.getByText('Effective policy: Paused by repository policy.')).toBeVisible();
    await expect(sync).toHaveCount(0);
    await expect(page.getByRole('button', { name: 'Disable schedule' })).toBeVisible();
    const repoBlocked = await page.request.post(`${base}/${job}/run`);
    assert.equal(repoBlocked.status(), 403);
    assert.match(await repoBlocked.text(), /paused for this repository/);
    const ownerPause = await page.request.put(teamPolicy, { data: { policy: 'paused' } });
    assert.equal(ownerPause.status(), 200);
    await choice.selectOption('inherit');
    await save.click();
    await expect(choice).toHaveValue('inherit');
    await expect(policy.getByText('Effective policy: Paused by Team policy.')).toBeVisible();
    const teamBlocked = await page.request.post(`${base}/${job}/run`);
    assert.equal(teamBlocked.status(), 403);
    assert.match(await teamBlocked.text(), /paused by the owning Team/);
    const ownerReset = await page.request.put(teamPolicy, { data: { policy: 'inherit' } });
    assert.equal(ownerReset.status(), 200);
    await page.getByRole('button', { name: 'Refresh status' }).click();
    await expect(policy.getByText('Effective policy: No policy pause.')).toBeVisible();
    await expect(sync).toBeVisible();
    const final = await page.request.get(base);
    assert.equal(final.status(), 200);
    const listing = await final.json();
    assert.equal(listing.mirrors[0]?.id, job);
    assert.equal(listing.mirrors[0]?.enabled, true);
    assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true);
    assert.deepEqual(errors, []);
    await page.close();
    console.log(`Repository mirror policy workflow passed at ${width}px`);
  }
} finally {
  await browser.close();
}
