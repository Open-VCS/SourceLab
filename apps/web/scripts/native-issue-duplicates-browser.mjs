import assert from 'node:assert/strict';
import { expect } from '@playwright/test';

const group = (page) => page.getByRole('region', { name: 'Duplicates', exact: true });
const issueLink = (page, issue) => group(page).getByRole('link', { name: `#${issue.number} ${issue.title}`, exact: true });

export async function verifyIssueDuplicates(browser, origin, signIn, repository = '/issue-owner/issue-shelf') {
  const issuePath = (issue) => `${repository}/issues/${issue.id}`;
  const action = 'Mark as duplicate';
  for (const [width, colour, touch] of [[1440, 'light', false], [390, 'dark', true], [320, 'light', true]]) {
    const context = await browser.newContext({ baseURL: origin, viewport: { width, height: 850 }, colorScheme: colour, hasTouch: touch });
    try {
      await signIn(context.request);
      const repo = await (await context.request.get('/api/v1/repos/by-path' + repository)).json();
      const csrf = (await context.cookies()).find(({ name }) => name === 'sourcelab_csrf')?.value;
      assert.ok(csrf);
      const headers = { Origin: origin, 'X-CSRF-Token': csrf };
      async function create(title, body = '') {
        const result = await context.request.post(`/api/v1/repos/${repo.id}/issues`, {
          headers, data: { title: `${title} ${width}`, body },
        });
        assert.equal(result.status(), 201, await result.text());
        const issue = await result.json();
        assert.ok(Number.isInteger(issue.number) && issue.number > 0);
        return issue;
      }
      const duplicate = await create('Duplicate: missing renderer', 'Existing **description**.');
      const canonical = await create('Rendering: canonical work');
      const second = await create('Duplicate: second renderer report');
      const base = `/api/v1/repos/${repo.id}/issues`;
      const api = (source, target) => `${base}/${source.id}/duplicates/${target.id}`;
      const comment = await context.request.post(`/api/v1/issues/${duplicate.id}/comments`, {
        headers, data: { body: 'Keep this historical discussion.' },
      });
      assert.equal(comment.status(), 201, await comment.text());

      const page = await context.newPage();
      await page.goto(issuePath(duplicate));
      await expect(group(page).getByText('No duplicate links.')).toBeVisible();
      const mark = (p) => group(p).getByRole('button', { name: action, exact: true });
      await (touch ? mark(page).tap() : mark(page).press('Enter'));
      const dialog = page.getByRole('dialog', { name: action, exact: true });
      const search = dialog.getByRole('searchbox', { name: 'Find an issue by #number, title or description' });
      await expect(dialog).toBeVisible();
      await search.fill(`#${canonical.number}`);
      await search.press('Enter');
      const candidate = dialog.getByRole('radio', { name: `#${canonical.number} ${canonical.title}`, exact: true });
      await expect(candidate).toBeVisible();
      await expect(dialog.getByRole('radio')).toHaveCount(1);
      await candidate.check();
      await dialog.getByRole('button', { name: action, exact: true }).click();
      await expect(dialog).toBeHidden();
      await expect(group(page).getByRole('heading')).toBeFocused();
      await expect(group(page).getByText('Duplicate of', { exact: true })).toBeVisible();
      await expect(issueLink(page, canonical)).toHaveAttribute('href', issuePath(canonical));
      await expect(page.getByRole('button', { name: 'Close issue', exact: true })).toBeVisible();
      await expect(page.getByText('Keep this historical discussion.')).toBeVisible();
      await expect(page.getByText('Existing description.')).toBeVisible();

      const linkSecond = await context.request.put(api(second, canonical), { headers });
      assert.equal(linkSecond.status(), 204, await linkSecond.text());
      await issueLink(page, canonical).click();
      await expect(page).toHaveURL(origin + issuePath(canonical));
      await expect(group(page).getByText('2 issues mark this as their canonical issue.')).toBeVisible();
      await expect(issueLink(page, duplicate)).toBeVisible();
      await expect(issueLink(page, second)).toBeVisible();
      await expect(page.getByRole('button', { name: 'Delete issue', exact: true })).toHaveCount(0);
      await page.getByRole('link', { name: 'Remove duplicate links before deleting', exact: true }).click();
      await expect(page).toHaveURL(/#issue-duplicates$/);
      const deletion = await context.request.delete(`${base}/${canonical.id}`, { headers });
      assert.equal(deletion.status(), 409, await deletion.text());
      await expect(group(page).getByRole('button', { name: action, exact: true })).toHaveCount(0);

      const guest = await browser.newPage({ baseURL: origin, viewport: { width, height: 850 } });
      try {
        await guest.goto(issuePath(canonical));
        await expect(issueLink(guest, duplicate)).toBeVisible();
        await expect(group(guest).getByRole('button', { name: /Remove duplicate link/ })).toHaveCount(0);
      } finally {
        await guest.close();
      }

      await group(page).getByRole('button', { name: `Remove duplicate link for #${second.number} ${second.title}`, exact: true }).click();
      await expect(group(page).getByText('1 issue marks this as its canonical issue.')).toBeVisible();
      await issueLink(page, duplicate).click();
      await expect(page).toHaveURL(origin + issuePath(duplicate));
      await page.reload();
      await expect(issueLink(page, canonical)).toBeVisible();
      await page.getByRole('button', { name: 'Close issue', exact: true }).click();
      await expect(page.getByRole('button', { name: 'Reopen issue', exact: true })).toBeVisible();
      await expect(issueLink(page, canonical)).toBeVisible();
      await group(page).getByRole('button', { name: 'Remove duplicate link', exact: true }).click();
      await expect(group(page).getByText('No duplicate links.')).toBeVisible();
      await expect(page.getByRole('button', { name: 'Reopen issue', exact: true })).toBeVisible();
      await expect(page.getByText('Keep this historical discussion.')).toBeVisible();
      await page.goto(issuePath(canonical));
      await expect(group(page).getByText('No duplicate links.')).toBeVisible();
      await expect(page.getByRole('button', { name: 'Delete issue', exact: true })).toBeVisible();

      // A second authorized editor links the same duplicate while the
      // first editor's picker is still showing their original choice.
      await page.goto(issuePath(duplicate));
      await mark(page).click();
      await search.fill(second.title);
      await search.press('Enter');
      await dialog.getByRole('radio', { name: `#${second.number} ${second.title}`, exact: true }).check();
      const concurrent = await context.request.put(api(duplicate, canonical), { headers });
      assert.equal(concurrent.status(), 204, await concurrent.text());
      await dialog.getByRole('button', { name: action, exact: true }).click();
      await expect(dialog.getByRole('alert')).toContainText('already has a canonical issue');
      await dialog.getByRole('button', { name: 'Cancel', exact: true }).click();
      await expect(dialog).toBeHidden();
      await page.reload();
      await expect(issueLink(page, canonical)).toBeVisible();
      await expect(issueLink(page, second)).toHaveCount(0);
      assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true);
      console.log(`Issue duplicates at ${width}px: exact #number lookup, bidirectional links, explicit delete guard, retained discussion/open-close, anonymous read, clean removal, stale picker recovery and no overflow.`);
    } finally {
      await context.close();
    }
  }
}

if (process.argv[2] === '--stock-lore') {
  const [, , , origin, native] = process.argv;
  const { chromium } = await import('@playwright/test');
  const browser = await chromium.launch({
    args: ['--no-sandbox'],
    ...(process.env.SOURCELAB_TEST_CHROMIUM ? { executablePath: process.env.SOURCELAB_TEST_CHROMIUM } : {}),
  });
  try {
    await verifyIssueDuplicates(browser, origin, async (request) => {
      const login = await request.post(origin + '/api/v1/auth/login', {
        headers: { Origin: origin },
        data: { email: 'mirrorowner@example.test', password: 'disposable-strong-password' },
      });
      assert.equal(login.status(), 200, await login.text());
    }, '/' + native);
  } finally {
    await browser.close();
  }
}
