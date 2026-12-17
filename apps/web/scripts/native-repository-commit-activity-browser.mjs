import assert from 'node:assert/strict';
import { chromium, expect } from '@playwright/test';

const [origin, repo] = process.argv.slice(2);
assert(origin?.startsWith('http://localhost:'), 'Use only the disposable SourceLab test fixture.');
const executablePath = process.env.SOURCELAB_TEST_CHROMIUM;
const browser = await chromium.launch({ args: ['--no-sandbox'], ...(executablePath ? { executablePath } : {}) });
try {
  for (const [width, colorScheme] of [[1440, 'light'], [390, 'dark']]) {
    const page = await browser.newPage({ viewport: { width, height: 850 }, colorScheme, timezoneId: 'Pacific/Kiritimati' });
    const session = await page.request.post(origin + '/api/v1/auth/login', {
      headers: { Origin: origin },
      data: { email: 'mirrorowner@example.test', password: 'disposable-strong-password' },
    });
    assert.equal(session.status(), 200);
    const pending = page.waitForResponse(response => new URL(response.url()).pathname === `/api/v1/repos/${repo}/activity`);
    await page.goto(origin + '/mirrorowner/all-source-activity/activity');
    assert.equal((await pending).status(), 200);
    const commits = page.getByRole('region', { name: 'Lore commit activity' });
    await expect(commits.getByText('4 commits in this period.', { exact: true })).toBeVisible({ timeout: 62_000 });
    await expect(commits.getByText('Lore reported 2 active branches.', { exact: true })).toBeVisible();
    await expect(page.getByRole('region', { name: 'Commits trend' })).toBeVisible();
    await page.getByText('Exact daily counts', { exact: true }).press('Enter');
    const days = page.getByRole('table', { name: 'Recorded contributions, newest first (UTC)' });
    await expect(days.getByRole('columnheader', { name: 'Commits', exact: true })).toBeVisible();
    await expect(days.locator('tbody > tr')).toHaveCount(30);
    const contributors = page.getByRole('table', { name: 'Commit contributors, most commits first' });
    await expect(contributors.getByText('Verified web account', { exact: true })).toBeVisible();
    await expect(contributors.getByRole('link')).toHaveCount(0);
    assert.equal(await page.evaluate(() => document.documentElement.scrollWidth), width);
    await page.close();
    console.log(`${width}px ${colorScheme}: real Activity rendered the unique revisions, two active tips, the UTC calendar and truthful contributors.`);
  }
} finally {
  await browser.close();
}
