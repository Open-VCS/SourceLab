import assert from 'node:assert/strict';
import { chromium, expect } from '@playwright/test';
import { verifyIssueThread } from './native-issue-thread-browser.mjs';
import { verifyIssueDuplicates } from './native-issue-duplicates-browser.mjs';
import { verifyIssueDependencies } from './native-issue-dependencies-browser.mjs';
import { verifyGlobalWorkSearch } from './native-global-work-search.mjs';

const [origin, teamId, privateIssue, privateRepo] = process.argv.slice(2);
async function signIn(request) {
  const login = await request.post(`${origin}/api/v1/auth/login`, {
    headers: { Origin: origin },
    data: { email: 'issues@example.test', password: 'disposable-issue-fixture-password' },
  });
  assert.equal(login.status(), 200);
}

const browser = await chromium.launch({
  args: ['--no-sandbox'],
  ...(process.env.SOURCELAB_TEST_CHROMIUM ? { executablePath: process.env.SOURCELAB_TEST_CHROMIUM } : {}),
});
try {
  for (const [width, colorScheme] of [[1440, 'light'], [390, 'dark'], [320, 'light']]) {
    const page = await browser.newPage({ viewport: { width, height: 850 }, colorScheme });
    await page.goto(`${origin}/issue-owner/issue-shelf/issues`);
    const pager = page.getByRole('navigation', { name: 'Issue pages' });
    const next = pager.getByRole('link', { name: 'Next' });
    const previous = pager.getByRole('link', { name: 'Previous' });
    const pageOne = pager.getByRole('link', { name: 'Page 1', exact: true });
    const pageTwo = pager.getByRole('link', { name: 'Page 2', exact: true });
    const row = (number) => page.getByRole('link', { name: `Issue specimen ${number}`, exact: true });
    await expect(pager.getByRole('status')).toHaveText('Page 1 of 2');
    await expect(previous).toHaveCount(0);
    await expect(pageOne).toHaveAttribute('aria-current', 'page');
    await expect(row('27')).toBeVisible();
    await expect(row('01')).toHaveCount(0);

    await pageTwo.press('Enter');
    await expect(page).toHaveURL(/issues\?page=2$/);
    await expect(pager.getByRole('status')).toHaveText('Page 2 of 2');
    await expect(pageTwo).toHaveAttribute('aria-current', 'page');
    await expect(pageTwo).toBeFocused();
    await expect(next).toHaveCount(0);
    await expect(row('01')).toBeVisible();
    await expect(row('27')).toHaveCount(0);
    await previous.click();
    await expect(pager.getByRole('status')).toHaveText('Page 1 of 2');
    await expect(row('27')).toBeVisible();

    await next.click();
    await expect(pager.getByRole('status')).toHaveText('Page 2 of 2');
    await page.getByRole('searchbox', { name: 'Search issues' }).fill('specimen 27');
    await page.getByRole('button', { name: 'Search', exact: true }).click();
    await expect(row('27')).toBeVisible();
    await expect(pager).toHaveCount(0);
    assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true);
    const searchIssues = page.getByRole('searchbox', { name: 'Search issues' });
    await page.reload();
    await expect(searchIssues).toHaveValue('specimen 27');
    await expect(page.getByRole('button', { name: 'Clear all filters' })).toHaveCount(0);
    await expect(row('27')).toBeVisible();
    await expect(pager).toHaveCount(0);
    await searchIssues.fill('  SPECIMEN 01  ');
    await searchIssues.press('Enter');
    await expect(row('01')).toBeVisible();
    await expect(row('27')).toHaveCount(0);
    await page.getByRole('button', { name: 'Clear search' }).click();
    await expect(row('27')).toBeVisible();
    await expect(searchIssues).toBeFocused();
    await page.goBack();
    await expect(searchIssues).toHaveValue('SPECIMEN 01');
    await expect(row('01')).toBeVisible();
    await page.goto(`${origin}/issue-team`);
    await expect(page.getByRole('button', { name: 'Issue board', exact: true })).toHaveCount(0);
    assert.equal((await page.request.get(`${origin}/api/v1/teams/${teamId}/issue-board`)).status(), 401);

    await signIn(page.request);
    await page.goto(`${origin}/issue-owner/issue-shelf?view=pulls`);
    const searchPulls = page.getByRole('searchbox', { name: 'Search pull requests' });
    const pull = (name) => page.getByRole('link', { name, exact: true });
    const tabs = page.getByRole('navigation', { name: 'Pull request status' });
    await expect(pull('Pull specimen 27')).toBeVisible();
    await expect(pull('Older change')).toHaveCount(0);
    const pullPager = page.getByRole('navigation', { name: 'Pull request pages' });
    const secondPullPage = pullPager.getByRole('link', { name: 'Page 2', exact: true });
    await expect(pullPager.getByRole('status')).toHaveText('Page 1 of 2');
    await secondPullPage.press('Enter');
    await expect(page).toHaveURL(/view=pulls&page=2$/);
    await expect(pull('Older change')).toBeVisible();
    await expect(secondPullPage).toHaveAttribute('aria-current', 'page');
    await expect(secondPullPage).toBeFocused();
    await expect(pull('Pull specimen 27')).toHaveCount(0);
    await searchPulls.fill('renderer %_! +&');
    await searchPulls.press('Enter');
    await expect(page).toHaveURL((url) => url.searchParams.get('q') === 'renderer %_! +&' && !url.searchParams.has('page'));
    await expect(pullPager).toHaveCount(0);
    await expect(pull('Older change')).toBeVisible();
    await expect(pull('Pull specimen 27')).toHaveCount(0);
    await tabs.getByRole('link', { name: 'Closed' }).click();
    await expect(pull('Merged change')).toBeVisible();
    await expect(pull('Unrelated change')).toHaveCount(0);
    await page.reload();
    await expect(searchPulls).toHaveValue('renderer %_! +&');
    await expect(pull('Merged change')).toBeVisible();
    await expect(pull('Unrelated change')).toHaveCount(0);
    assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true);
    await page.getByRole('button', { name: 'Clear search' }).click();
    await expect(pull('Unrelated change')).toBeVisible();
    await expect(searchPulls).toBeFocused();
    await page.goBack();
    await expect(searchPulls).toHaveValue('renderer %_! +&');
    await expect(pull('Unrelated change')).toHaveCount(0);
    await searchPulls.fill('missing change');
    await searchPulls.press('Enter');
    await expect(page.getByText('No closed pull requests match your search.')).toBeVisible();
    console.log(`Repository search at ${width}px: off-page issues and PRs, literal punctuation, Closed includes Merged, reload/back, clear, empty results.`);

    await page.goto(`${origin}/issue-owner/issue-shelf/issues/board`);
    await page.getByRole('searchbox', { name: 'Find an issue' }).fill('specimen 27');
    await page.getByRole('button', { name: 'Search issues' }).click();
    const candidate = page.getByRole('combobox', { name: 'Issue to add' });
    await candidate.selectOption({ label: 'Issue specimen 27 (open)' });
    await page.getByRole('button', { name: 'Add card' }).click();
    await expect(page.getByRole('region', { name: /^To do/ }).getByRole('link', { name: 'Issue specimen 27' })).toBeVisible();
    await page.getByRole('combobox', { name: 'Move Issue specimen 27 to column' }).selectOption('done');
    await expect(page.getByRole('region', { name: /^Done/ }).getByRole('link', { name: 'Issue specimen 27' })).toBeVisible();

    await page.goto(`${origin}/issue-team`);
    await page.getByRole('button', { name: 'Issue board', exact: true }).click();
    const board = page.getByRole('region', { name: 'Team issue board' });
    await expect(board.getByRole('region', { name: /^Done/ }).getByRole('link', { name: 'Issue specimen 27' })).toBeVisible();
    const privateLink = board.getByRole('region', { name: /^In progress/ }).getByRole('link', { name: 'Private team board issue' });
    await expect(privateLink).toHaveAttribute('href', `/issue-owner/private-board/issues/${privateIssue}`);
    await expect(board.getByText('issue-owner/issue-shelf')).toBeVisible();
    assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true);
    await page.getByRole('button', { name: 'Project board', exact: true }).click();
    const projectBoard = page.getByRole('region', { name: 'Team project board' });
    await projectBoard.getByRole('searchbox', { name: 'Find a team issue' }).fill('Private team board issue');
    await projectBoard.getByRole('button', { name: 'Search issues' }).click();
    await projectBoard.getByRole('combobox', { name: 'Issue to add' }).selectOption({ label: 'private-board: Private team board issue' });
    await projectBoard.getByRole('button', { name: 'Add card' }).click();
    await expect(projectBoard.getByRole('region', { name: /^To do/ }).getByRole('link', { name: 'Private team board issue' })).toBeVisible();
    await projectBoard.getByRole('combobox', { name: 'Move Private team board issue to column' }).selectOption('done');
    await expect(projectBoard.getByRole('region', { name: /^Done/ }).getByRole('link', { name: 'Private team board issue' })).toBeVisible();
    assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true);
    await projectBoard.getByRole('button', { name: 'Remove Private team board issue from project board' }).click();
    await expect(projectBoard.getByRole('link', { name: 'Private team board issue' })).toHaveCount(0);
    await projectBoard.getByRole('button', { name: 'Search issues' }).click();
    await projectBoard.getByRole('combobox', { name: 'Issue to add' }).selectOption({ label: 'private-board: Private team board issue' });
    await projectBoard.getByRole('button', { name: 'Add card' }).click();
    await expect(projectBoard.getByRole('link', { name: 'Private team board issue' })).toBeVisible();
    const csrf = (await page.context().cookies()).find(({ name }) => name === 'sourcelab_csrf')?.value;
    assert.ok(csrf);
    const feature = async (value) => page.request.patch(`${origin}/api/v1/repos/${privateRepo}`, {
      headers: { Origin: origin, 'X-CSRF-Token': csrf }, data: { issues_enabled: value },
    });
    assert.equal((await feature(false)).status(), 200);
    await page.reload();
    await page.getByRole('button', { name: 'Project board', exact: true }).click();
    await expect(projectBoard.getByRole('link', { name: 'Private team board issue' })).toHaveCount(0);
    await projectBoard.getByRole('button', { name: 'Remove unavailable cards' }).click();
    await expect(projectBoard.getByText('0 of 100 cards used.')).toBeVisible();
    assert.equal((await feature(true)).status(), 200);
    await page.getByRole('button', { name: 'Issue board', exact: true }).click();
    await expect(privateLink).toBeVisible();
    await privateLink.click();
    await expect(page.getByRole('heading', { name: 'Private team board issue' })).toBeVisible();
    await page.goto(`${origin}/issue-owner/issue-shelf/issues/board`);
    await page.getByRole('button', { name: 'Remove Issue specimen 27 from board' }).click();
    await expect(page.getByRole('link', { name: 'Issue specimen 27' })).toHaveCount(0);
    await page.close();
    console.log(`Real SourceLab issue pagination at ${width}px ${colorScheme}: 27 issues, forward/back, filter reset, no horizontal overflow; team board combines public and private repository cards and routes to real issues.`);
  }
  const settingsPage = await browser.newPage({ viewport: { width: 320, height: 850 }, colorScheme: 'dark' });
  await signIn(settingsPage.request);
  async function savePageSize(size) {
    await settingsPage.goto(`${origin}/admin/settings?section=repositories`);
    await settingsPage.getByLabel('Work items per page', { exact: true }).fill(String(size));
    const persisted = settingsPage.waitForResponse((response) =>
      new URL(response.url()).pathname === '/api/v1/admin/configuration' && response.request().method() === 'PATCH');
    await settingsPage.getByRole('button', { name: 'Save changes', exact: true }).click();
    const response = await persisted;
    assert.equal(response.status(), 200, await response.text());
  }
  await savePageSize(3);
  await settingsPage.goto(`${origin}/issue-owner/issue-shelf/issues?page=5`);
  const configuredIssuePager = settingsPage.getByRole('navigation', { name: 'Issue pages' });
  await expect(configuredIssuePager.getByRole('status')).toHaveText('Page 5 of 9');
  await expect(configuredIssuePager.getByRole('link', { name: 'Page 5', exact: true })).toHaveAttribute('aria-current', 'page');
  await expect(configuredIssuePager.getByRole('link', { name: 'Page 9', exact: true })).toBeVisible();
  await expect(configuredIssuePager.getByRole('link')).toHaveCount(7);
  assert.equal(await settingsPage.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true);

  await settingsPage.goto(`${origin}/issue-owner/issue-shelf?view=pulls&page=5`);
  const configuredPullPager = settingsPage.getByRole('navigation', { name: 'Pull request pages' });
  await expect(configuredPullPager.getByRole('status')).toHaveText('Page 5 of 10');
  await expect(configuredPullPager.getByRole('link', { name: 'Page 10', exact: true })).toBeVisible();
  await expect(configuredPullPager.getByRole('link')).toHaveCount(7);
  assert.equal(await settingsPage.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true);

  await settingsPage.goto(`${origin}/search?q=specimen&kind=issue&page=5`);
  const globalPager = settingsPage.getByRole('navigation', { name: 'Search result pages' });
  await expect(globalPager.getByRole('status')).toHaveText('Page 5 of 9');

  await savePageSize(20);
  await settingsPage.goto(`${origin}/issue-owner/issue-shelf?view=pulls&page=5`);
  await expect(settingsPage).toHaveURL(/view=pulls&page=2$/);
  await expect(configuredPullPager.getByRole('status')).toHaveText('Page 2 of 2');
  await settingsPage.goto(`${origin}/issue-owner/issue-shelf/issues?page=5`);
  await expect(settingsPage).toHaveURL(/issues\?page=2$/);
  await expect(configuredIssuePager.getByRole('status')).toHaveText('Page 2 of 2');
  console.log('Real admin change: set 3 then restore 20; both lists changed without restart, long ranges stayed bounded at 320px and stale URLs corrected.');
  await settingsPage.close();
  await verifyGlobalWorkSearch(browser, origin, signIn, privateIssue);
  await verifyIssueThread(browser, origin, signIn);
  await verifyIssueDependencies(browser, origin, signIn);
  await verifyIssueDuplicates(browser, origin, signIn);
} finally {
  await browser.close();
}
