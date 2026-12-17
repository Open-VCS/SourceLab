import assert from 'node:assert/strict';
import { expect } from '@playwright/test';

export async function verifyGlobalWorkSearch(browser, origin, signIn, privateIssue) {
  for (const [width, colorScheme] of [[1440, 'light'], [390, 'dark'], [320, 'light']]) {
    const page = await browser.newPage({ viewport: { width, height: 850 }, colorScheme });
    try {
      const searchSection = page.getByRole('main');
      const tabs = page.getByRole('navigation', { name: 'Search result type' });
      const pager = page.getByRole('navigation', { name: 'Search result pages' });
      const issue = searchSection.getByRole('link', { name: 'Issue specimen 01', exact: true });
      const privateLink = searchSection.getByRole('link', { name: 'Private team board issue', exact: true });

      await page.goto(`${origin}/explore`);
      const header = page.getByRole('banner');
      if (width < 641) await header.getByRole('button', { name: 'Repository search', exact: true }).click();
      const headerSearch = header.getByRole('searchbox', { name: 'Search repositories', exact: true });
      await headerSearch.fill('issue');
      await headerSearch.press('Enter');
      await expect(searchSection.getByRole('link', { name: 'issue-owner/issue-shelf', exact: true })).toBeVisible();
      await expect(tabs.getByRole('link', { name: 'Repositories', exact: true })).toHaveAttribute('aria-current', 'page');
      await tabs.getByRole('link', { name: 'Issues', exact: true }).press('Enter');
      await expect(searchSection.getByText('27 issues found', { exact: true })).toBeVisible();
      await expect(issue).toHaveCount(0);
      await expect(privateLink).toHaveCount(0);
      await pager.getByRole('link', { name: 'Page 2', exact: true }).press('Enter');
      await expect(page).toHaveURL(`${origin}/search?q=issue&kind=issue&page=2`);
      await expect(pager.getByRole('status')).toHaveText('Page 2 of 2');
      await expect(privateLink).toHaveCount(0);
      await issue.press('Enter');
      await expect(page.getByRole('heading', { name: 'Issue specimen 01', exact: true })).toBeVisible();
      await page.goBack();
      await expect(issue).toBeVisible();
      await page.reload();
      await expect(pager.getByRole('status')).toHaveText('Page 2 of 2');

      await tabs.getByRole('link', { name: 'Pull requests', exact: true }).click();
      await expect(searchSection.getByRole('heading', { name: 'Sign in to search pull requests' })).toBeVisible();
      const signInLink = searchSection.getByRole('link', { name: 'Sign in', exact: true });
      await expect(signInLink).toHaveAttribute('href', '/sign-in?return_to=%2Fsearch%3Fq%3Dissue%26kind%3Dpull');

      await signIn(page.request);
      await page.goto(`${origin}/search?q=issue&kind=issue&page=2`);
      await expect(searchSection.getByText('28 issues found', { exact: true })).toBeVisible();
      await expect(issue).toBeVisible();
      await expect(privateLink).toHaveAttribute('href', `/issue-owner/private-board/issues/${privateIssue}`);
      await privateLink.click();
      await expect(page.getByRole('heading', { name: 'Private team board issue', exact: true })).toBeVisible();
      await page.goBack();
      await tabs.getByRole('link', { name: 'Pull requests', exact: true }).click();
      const pullSearch = searchSection.getByRole('searchbox', { name: 'Search pull requests', exact: true });
      await pullSearch.fill('renderer %_! +&');
      await pullSearch.press('Enter');
      await expect(searchSection.getByText('3 pull requests found', { exact: true })).toBeVisible();
      await expect(searchSection.getByRole('link', { name: 'Older change', exact: true })).toBeVisible();
      await expect(searchSection.getByRole('link', { name: 'Merged change', exact: true })).toBeVisible();
      const privatePull = searchSection.getByRole('link', { name: 'Private render change', exact: true });
      await expect(privatePull).toHaveAttribute('href', /^\/issue-owner\/private-board\/pulls\/[a-f0-9-]+$/);
      await expect(searchSection.getByRole('link', { name: 'Unrelated change', exact: true })).toHaveCount(0);
      assert.equal(await page.evaluate(() => document.documentElement.scrollWidth), width);
      await privatePull.click();
      await expect(searchSection.getByRole('heading', { name: 'Private render change', exact: true })).toBeVisible();
      await page.goBack();
      await expect(pullSearch).toHaveValue('renderer %_! +&');
      console.log(`Global search at ${width}px: header, separate scopes, public/private ACLs, cross-repository results, literal search, numbered page, detail links and Back.`);
    } finally {
      await page.close();
    }
  }
}
