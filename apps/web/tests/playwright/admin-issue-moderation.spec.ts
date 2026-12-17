import { expect, test, type BrowserContext } from './fixture';

const layouts = [[320, 'light'], [390, 'dark'], [1440, 'light']] as const;
const repoID = '00000000-0000-4000-8000-000000000001';
const issueID = '00000000-0000-4000-8000-000000000002';
const mutationPath = `/api/v1/admin/repositories/${repoID}/issues/${issueID}`;

for (const [width, colorScheme] of layouts) {
  test(`keyboard confirmation for exact admin issue deletion at ${width}px`, async ({ page }, info) => {
    test.skip(info.project.name !== 'preview', 'Production frontend fixture.');
    await page.setViewportSize({ width, height: 830 });
    await page.emulateMedia({ colorScheme });
    await page.route('**/api/v1/auth/me', (route) => route.fulfill({
      json: { user: { id: issueID, username: 'admin', email: 'admin@example.test', is_admin: true } },
    }));
    await page.route('**/api/v1/admin/repositories**', (route) => {
      if (new URL(route.request().url()).pathname !== '/api/v1/admin/repositories') return route.fallback();
      return route.fulfill({ json: { items: [
        { id: repoID, slug: 'private-repo', owner: 'owner', project: 'Engine', team: 'Build', visibility: 'private', state: 'active', archived: false, issues_enabled: true },
        { id: issueID, slug: 'archived-repo', owner: 'owner', project: 'Engine', team: 'Build', visibility: 'private', state: 'active', archived: true, issues_enabled: true },
        { id: '00000000-0000-4000-8000-000000000003', slug: 'issues-disabled', owner: 'owner', project: 'Engine', team: 'Build', visibility: 'private', state: 'active', archived: false, issues_enabled: false },
      ], next_after: null } });
    });
    let attempts = 0;
    let finishFailure: (() => void) | undefined;
    await page.route(`**${mutationPath}`, async (route) => {
      expect(route.request().method()).toBe('DELETE');
      attempts += 1;
      if (attempts === 1) {
        await new Promise<void>((resolve) => { finishFailure = resolve; });
        await route.fulfill({ status: 404, json: { error: 'Issue not found in the selected active repository with issues enabled.' } });
      } else await route.fulfill({ status: 204 });
    });
    await page.goto('/admin/repositories');
    const trigger = page.getByRole('button', { name: 'Manage issue in private-repo' });
    await expect(page.getByRole('button', { name: /Manage issue in (archived-repo|issues-disabled)/ })).toHaveCount(0);
    await trigger.press('Enter');
    let dialog = page.getByRole('dialog', { name: 'Manage issue' });
    const id = dialog.getByRole('textbox', { name: 'Issue UUID' });
    await expect(id).toBeFocused();
    await id.fill('not-an-issue-id');
    await dialog.getByRole('button', { name: 'Delete issue', exact: true }).press('Enter');
    await expect(dialog.getByRole('alert')).toContainText('Enter the issue UUID');
    await expect(id).toBeFocused();
    await id.fill(issueID);
    await dialog.getByRole('button', { name: 'Delete issue', exact: true }).press('Enter');
    dialog = page.getByRole('dialog', { name: 'Delete issue?' });
    await expect(dialog.getByRole('button', { name: 'Cancel' })).toBeFocused();
    await expect(dialog.getByText(issueID)).toBeVisible();
    await dialog.getByRole('button', { name: 'Cancel' }).press('Enter');
    await expect(dialog).toBeHidden();
    await expect(trigger).toBeFocused();
    expect(attempts).toBe(0);

    await trigger.press('Enter');
    dialog = page.getByRole('dialog', { name: 'Manage issue' });
    await dialog.getByRole('textbox', { name: 'Issue UUID' }).fill(issueID);
    await dialog.getByRole('button', { name: 'Delete issue', exact: true }).press('Enter');
    dialog = page.getByRole('dialog', { name: 'Delete issue?' });
    await dialog.getByRole('button', { name: 'Confirm deletion' }).press('Enter');
    await expect.poll(() => attempts).toBe(1);
    const pending = dialog.getByRole('button', { name: 'Saving…' });
    await expect(pending).toBeFocused();
    await page.keyboard.press('Enter');
    await page.keyboard.press('Escape');
    await expect(dialog).toBeVisible();
    finishFailure?.();
    await expect(dialog.getByRole('alert')).toContainText('Issue not found');
    const retry = dialog.getByRole('button', { name: 'Confirm deletion' });
    await expect(retry).toBeFocused();
    await retry.press('Enter');
    await expect(page.getByRole('status')).toContainText('Issue deleted in private-repo.');
    expect(attempts).toBe(2);
    await expect(trigger).toBeFocused();
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
    if (width === 1440) {
      await page.route('**/api/v1/instance', (route) => route.fulfill({ json: {
        name: 'SourceLab', default_repository_visibility: 'private', allow_public_registration: false, read_only: true,
      } }));
      await page.reload();
      await expect(page.getByRole('heading', { name: 'private-repo' })).toBeVisible();
      await expect(trigger).toHaveCount(0);
    }
  });
}

test('real application: hidden private issue can be moderated by exact ID, without access', async ({ browser, baseURL }, info) => {
  test.skip(info.project.name !== 'api' || process.env.SOURCELAB_TEST_ADMIN_MODERATION !== '1', 'Requires a fresh dedicated SourceLab server and stock Lore.');
  if (!baseURL) throw new Error('SourceLab URL required');
  const admin = await browser.newContext({ baseURL });
  const owner = await browser.newContext({ baseURL });
  try {
    const tag = Date.now().toString(36);
    const register = async (context: BrowserContext, name: string) => {
      const res = await context.request.post('/api/v1/auth/register', {
        headers: { Origin: baseURL },
        data: { username: name, email: `${name}@example.test`, password: 'disposable-issue-moderation-secret' },
      });
      expect(res.status(), await res.text()).toBe(201);
      const csrf = (await context.cookies()).find(({ name }) => name === 'sourcelab_csrf')?.value;
      if (!csrf) throw new Error('Missing CSRF token');
      const { user } = (await res.json()) as { user: { is_admin: boolean } };
      return { headers: { Origin: baseURL, 'X-CSRF-Token': csrf }, admin: user.is_admin };
    };
    const operator = await register(admin, `operator-${tag}`);
    const member = await register(owner, `owner-${tag}`);
    expect(operator.admin).toBe(true);
    expect(member.admin).toBe(false);
    const create = async (path: string, data: Record<string, string>) => {
      const res = await owner.request.post(path, { headers: member.headers, data });
      expect(res.status(), await res.text()).toBe(201);
      return (await res.json()) as { id: string };
    };
    const team = await create('/api/v1/teams', { name: 'Private engine team', slug: `issue-${tag}` });
    const project = await create(`/api/v1/teams/${team.id}/projects`, { name: 'Engine', slug: 'engine' });
    const repo = await create(`/api/v1/projects/${project.id}/repos`, { slug: 'moderation-fixture', visibility: 'private' });
    const repoAPI = `/api/v1/repos/${repo.id}`;
    const page = await admin.newPage();
    await page.goto('/admin/repositories');
    const trigger = page.getByRole('button', { name: 'Manage issue in moderation-fixture' });
    for (const [width, colorScheme] of layouts) {
      await page.setViewportSize({ width, height: 830 });
      await page.emulateMedia({ colorScheme });
      const title = `Owner-only issue name ${width}`;
      const issue = await create(`${repoAPI}/issues`, { title, body: 'Private description does not appear in Administration.' });
      const detail = `${repoAPI}/issues/${issue.id}`;
      expect((await admin.request.get(repoAPI)).status()).toBe(404);
      expect((await admin.request.get(detail)).status()).toBe(403);
      await trigger.press('Enter');
      const entry = page.getByRole('dialog', { name: 'Manage issue' });
      await entry.getByRole('textbox').fill(issue.id);
      await entry.getByRole('button', { name: 'Close issue', exact: true }).press('Enter');
      const close = page.getByRole('dialog', { name: 'Close issue?' });
      await expect(close.getByRole('button', { name: 'Cancel' })).toBeFocused();
      await close.getByRole('button', { name: 'Confirm close' }).press('Enter');
      await expect(page.getByRole('status')).toContainText('Issue closed in moderation-fixture.');
      const afterClose = await owner.request.get(detail);
      expect(await afterClose.json()).toMatchObject({ title, state: 'closed' });

      await trigger.press('Enter');
      await entry.getByRole('textbox').fill(issue.id);
      await entry.getByRole('button', { name: 'Delete issue', exact: true }).press('Enter');
      const remove = page.getByRole('dialog', { name: 'Delete issue?' });
      await expect(remove.getByRole('button', { name: 'Cancel' })).toBeFocused();
      await remove.getByRole('button', { name: 'Cancel' }).press('Enter');
      expect((await owner.request.get(detail)).status()).toBe(200);
      await expect(trigger).toBeFocused();
      await trigger.press('Enter');
      await entry.getByRole('textbox').fill(issue.id);
      await entry.getByRole('button', { name: 'Delete issue', exact: true }).press('Enter');
      await remove.getByRole('button', { name: 'Confirm deletion' }).press('Enter');
      await expect(page.getByRole('status')).toContainText('Issue deleted in moderation-fixture.');
      expect((await owner.request.get(detail)).status()).toBe(404);
      expect((await admin.request.get(repoAPI)).status()).toBe(404);
      await expect(page.getByText(title)).toHaveCount(0);
      expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
    }
  } finally {
    await admin.close();
    await owner.close();
  }
});
