import assert from 'node:assert/strict';
import { expect } from '@playwright/test';

const controls = (page) => page.getByRole('region', { name: 'Blocking dependencies', exact: true });
const related = (page, direction, issue) => controls(page).getByRole('list', { name: direction, exact: true })
  .getByRole('link', { name: `#${issue.number} ${issue.title}`, exact: true });

async function selectIssue(page, action, issue) {
  await controls(page).getByRole('button', { name: action, exact: true }).click();
  const dialog = page.getByRole('dialog', { name: action, exact: true });
  const search = dialog.getByRole('searchbox', { name: 'Find an issue by title or description' });
  await search.fill(issue.title);
  await search.press('Enter');
  await dialog.getByRole('radio', { name: `#${issue.number} ${issue.title}`, exact: true }).check();
  await dialog.getByRole('button', { name: action, exact: true }).click();
  return dialog;
}

// This runs through the compiled issue page, production HTTP routes, and
// migrated SQLite in the same disposable fixture as repository pagination.
export async function verifyIssueDependencies(browser, origin, signIn) {
  for (const width of [1440, 390, 320]) {
    const context = await browser.newContext({ baseURL: origin, viewport: { width, height: 850 } });
    try {
      await signIn(context.request);
      const repoResponse = await context.request.get('/api/v1/repos/by-path/issue-owner/issue-shelf');
      assert.equal(repoResponse.status(), 200, await repoResponse.text());
      const { id: repo } = await repoResponse.json();
      const csrf = (await context.cookies()).find(({ name }) => name === 'sourcelab_csrf')?.value;
      assert.ok(csrf);
      async function create(title) {
        const response = await context.request.post(`/api/v1/repos/${repo}/issues`, {
          headers: { Origin: origin, 'X-CSRF-Token': csrf },
          data: { title: title + ' ' + width, body: '' },
        });
        assert.equal(response.status(), 201, await response.text());
        const issue = await response.json();
        assert.ok(Number.isInteger(issue.number) && issue.number > 0);
        return issue;
      }
      const a = await create('Dependencies: release build');
      const b = await create('Dependencies: runner provisioning');
      const c = await create('Dependencies: packaging');
      const issuePath = (issue) => `/issue-owner/issue-shelf/issues/${issue.id}`;
      const page = await context.newPage();
      await page.goto(issuePath(a));
      await expect(page.getByRole('heading', { name: 'Parent issue', exact: true })).toBeVisible();
      await expect(page.getByRole('heading', { name: 'Sub-issues', exact: true })).toBeVisible();
      await expect(controls(page).getByText('No blocking issues.', { exact: true })).toBeVisible();

      await expect(await selectIssue(page, 'Add blocking issue', b)).toBeHidden();
      const incoming = related(page, 'Blocked by', b);
      await expect(incoming).toHaveAttribute('href', issuePath(b));
      await incoming.click();
      await expect(page).toHaveURL(origin + issuePath(b));
      await expect(related(page, 'Blocks', a)).toBeVisible();

      await expect(await selectIssue(page, 'Add blocked issue', c)).toBeHidden();
      await expect(related(page, 'Blocks', c)).toBeVisible();
      await page.reload();
      await expect(related(page, 'Blocks', c)).toBeVisible();
      await related(page, 'Blocks', a).click();
      await expect(page).toHaveURL(origin + issuePath(a));

      const cycle = await selectIssue(page, 'Add blocked issue', b);
      await expect(cycle.getByRole('alert')).toContainText('would create a cycle');
      await cycle.getByRole('button', { name: 'Cancel', exact: true }).click();
      await expect(cycle).toBeHidden();
      await expect(controls(page).getByRole('button', { name: 'Add blocked issue', exact: true })).toBeFocused();
      await expect(page.getByRole('button', { name: 'Close issue', exact: true })).toBeVisible();
      await expect(controls(page).getByText('This issue does not block any issues.', { exact: true })).toBeVisible();

      await controls(page).getByRole('button', { name: `Remove blocking issue #${b.number} ${b.title}`, exact: true }).click();
      await expect(controls(page).getByText('No blocking issues.', { exact: true })).toBeVisible();
      await page.goto(issuePath(b));
      await expect(related(page, 'Blocks', c)).toBeVisible();
      await expect(related(page, 'Blocks', a)).toHaveCount(0);
      assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true);
      console.log(`Issue dependencies at ${width}px: real add, reciprocal navigation, cycle rejection, remove, unchanged status, and no page overflow.`);
    } finally {
      await context.close();
    }
  }
}
