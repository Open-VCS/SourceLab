import assert from 'node:assert/strict';
import { expect } from '@playwright/test';

const addComment = (page) => page.getByRole('textbox', { name: 'Add a comment' });
const comments = (page) => page.getByRole('region', { name: 'Comments' });
const metadata = (page) => page.getByRole('complementary', { name: 'Issue metadata' });

async function checkLayout(page, width) {
  const description = page.getByRole('region', { name: 'Issue description' });
  await expect(description.getByText('issue-owner', { exact: true })).toBeVisible();
  await expect(description.getByRole('link', { name: 'Build log' })).toHaveAttribute('href', '/issue-owner/issue-shelf/pipelines');
  await expect(description.locator('pre')).toContainText('checkout:');
  await expect(description).toContainText('Runner screenshot');
  await expect(description.locator('img')).toHaveCount(0); // Untrusted remote images stay text.
  await expect(comments(page).getByText('issue-responder', { exact: true })).toBeVisible();
  await expect(comments(page).locator('strong').filter({ hasText: /^Confirmed$/ })).toBeVisible();
  await expect(metadata(page).getByRole('heading', { name: 'Participants' })).toBeVisible();
  const [post, rail, replies] = await Promise.all([description, metadata(page), comments(page)].map((item) => item.boundingBox()));
  if (width === 1440) {
    assert.ok(post.x + post.width < rail.x && Math.abs(post.y - rail.y) < 2);
    assert.ok(Math.abs(post.x - replies.x) < 2 && Math.abs(post.width - replies.width) < 2);
  } else {
    assert.ok(rail.y >= post.y + post.height && replies.y >= rail.y + rail.height);
  }
  assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
}

async function editMetadata(page, milestone) {
  const panel = metadata(page);
  const remove = panel.getByRole('button', { name: 'Remove assignee issue-owner' });
  await remove.click();
  await expect(panel.getByText('Unassigned')).toBeVisible();
  await panel.getByRole('searchbox', { name: 'Search users to assign' }).fill('issue-owner');
  await panel.getByRole('button', { name: 'Find' }).click();
  await panel.getByRole('button', { name: 'issue-owner', exact: true }).click();
  await expect(remove).toBeVisible();
  const label = panel.getByRole('checkbox', { name: 'Bug' });
  await label.check();
  await expect(label).toBeChecked();
  const select = panel.getByRole('combobox', { name: 'Change milestone' });
  await select.selectOption(milestone.id);
  await expect(select).toBeEnabled();
  await page.reload();
  await expect(remove).toBeVisible();
  await expect(label).toBeChecked();
  await expect(select).toHaveValue(milestone.id);
}

// Run against the same disposable Go/SQLite server as pagination and board checks.
export async function verifyIssueThread(browser, origin, signIn) {
  const owner = await browser.newContext({ baseURL: origin });
  await signIn(owner.request);
  const { user } = await (await owner.request.get('/api/v1/auth/me')).json();
  const { id } = await (await owner.request.get('/api/v1/repos/by-path/issue-owner/issue-shelf')).json();
  const csrf = (await owner.cookies()).find(({ name }) => name === 'sourcelab_csrf')?.value;
  assert.ok(csrf);
  const headers = { Origin: origin, 'X-CSRF-Token': csrf };
  const api = `/api/v1/repos/${id}`;
  async function create(path, data) {
    const response = await owner.request.post(api + path, { headers, data });
    assert.ok(response.ok(), await response.text());
    return response.json();
  }
  await create('/labels', { name: 'Bug', description: '', color: '#cd4d40' });
  const milestone = await create('/milestones', { title: 'First preview', state: 'open', description: '' });
  const issue = await create('/issues', {
    title: 'Checkout fails after restarting the runner',
    body: ['## Report', '[Build log](/issue-owner/issue-shelf/pipelines)',
      '![Runner screenshot](https://example.invalid/runner.png)', ['```text', `checkout: ${'x'.repeat(300)}`, '```'].join('\n')].join('\n\n'),
    assignee_ids: [user.id],
  });
  const path = `/issue-owner/issue-shelf/issues/${issue.id}`;
  const reader = await browser.newPage({ baseURL: origin, viewport: { width: 390, height: 850 } });
  await reader.goto(path);
  await expect(reader.getByRole('heading', { name: issue.title })).toBeVisible();
  await expect(addComment(reader)).toHaveCount(0);
  const registered = await reader.request.post('/api/v1/auth/register', {
    headers: { Origin: origin },
    data: { email: 'responder@example.test', username: 'issue-responder', password: 'disposable-issue-fixture-password' },
  });
  assert.equal(registered.status(), 201, await registered.text());
  const responder = (await (await reader.request.get('/api/v1/auth/me')).json()).user;
  await reader.reload();
  await expect(reader.getByRole('heading', { name: issue.title })).toBeVisible();
  await expect(addComment(reader)).toHaveCount(0);
  await create('/collaborators', { user_id: responder.id, role: 'write' });
  await reader.reload();
  await addComment(reader).fill('**Confirmed** on Linux.');
  const preview = comments(reader).getByRole('button', { name: 'Preview' });
  await preview.click();
  await expect(reader.getByRole('region', { name: 'Markdown preview' }).locator('strong')).toHaveText('Confirmed');
  await comments(reader).getByRole('button', { name: 'Comment', exact: true }).click();
  await expect(addComment(reader)).toHaveValue('');
  await expect(comments(reader).getByText('issue-responder', { exact: true })).toBeVisible();

  // Remove write access while the form is already displayed. The API still
  // rejects the write, preserves the draft, and hides controls on refresh.
  await addComment(reader).fill('Draft after revocation');
  const revoked = await owner.request.delete(`${api}/collaborators/${responder.id}`, { headers });
  assert.equal(revoked.status(), 204);
  await comments(reader).getByRole('button', { name: 'Comment', exact: true }).click();
  await expect(comments(reader).getByRole('alert')).toBeVisible();
  await expect(addComment(reader)).toHaveValue('Draft after revocation');
  await reader.reload();
  await expect(comments(reader).getByText('issue-responder', { exact: true })).toBeVisible();
  await expect(addComment(reader)).toHaveCount(0);
  await expect(comments(reader).getByText('Draft after revocation')).toHaveCount(0);
  await expect(metadata(reader).getByRole('checkbox')).toHaveCount(0);
  await reader.close();

  for (const [width, colorScheme] of [[1440, 'dark'], [1440, 'light'], [390, 'dark'], [320, 'light']]) {
    const page = await owner.newPage();
    await page.setViewportSize({ width, height: 850 });
    await page.emulateMedia({ colorScheme });
    await page.goto(path);
    await checkLayout(page, width);
    if (width === 320) await editMetadata(page, milestone);
    const close = page.getByRole('button', { name: 'Close issue' });
    await addComment(page).fill('Unsent draft');
    if (width === 320) {
      const trigger = page.getByRole('link', { name: 'New issue' });
      await expect(trigger).toHaveAttribute('href', '/issue-owner/issue-shelf/issues/new');
      await trigger.click();
      const dialog = page.getByRole('dialog', { name: 'New issue' });
      const title = dialog.getByRole('textbox', { name: 'Title' });
      await title.fill('Second issue draft');
      await page.keyboard.press('Escape');
      await expect(trigger).toBeFocused();
      await expect(addComment(page)).toHaveValue('Unsent draft');
      await trigger.click();
      await expect(title).toHaveValue('Second issue draft');
      await dialog.getByRole('button', { name: 'Close new issue' }).click();
      await expect(dialog).toBeHidden();
      await expect(page).toHaveURL(origin + path);
    }
    await close.click();
    await expect(page.getByText(/^Issue closed /)).toBeVisible();
    await expect(addComment(page)).toHaveValue('Unsent draft');
    await page.getByRole('button', { name: 'Reopen issue' }).click();
    await expect(close).toBeEnabled();
    await page.reload();
    await expect(close).toBeVisible();
    await expect(page.getByText(/^Issue closed /)).toHaveCount(0);
    await page.close();
    console.log(`Issue thread: real comment, author, state and responsive layout at ${width}px ${colorScheme}`);
  }
  await owner.close();
}
