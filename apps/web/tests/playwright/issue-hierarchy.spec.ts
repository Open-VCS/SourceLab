import { expect, test } from './fixture';

for (const [width, colorScheme] of [[1440, 'light'], [390, 'dark']] as const) {
  test(`real server: link, inspect and remove sub-issues at ${width}px`, async ({ page, context, baseURL }, info) => {
    test.skip(info.project.name !== 'api', 'Requires a real SourceLab server and stock Lore.');
    if (!baseURL) throw new Error('SourceLab URL required');
    const username = `parent-${Date.now().toString(36)}-${width}`;
    const headers: Record<string, string> = { Origin: baseURL };
    const signup = await context.request.post('/api/v1/auth/register', {
      headers, data: { username, email: `${username}@example.test`, password: 'disposable-issue-hierarchy-password' },
    });
    expect(signup.status(), await signup.text()).toBe(201);
    const csrf = (await context.cookies()).find(({ name }) => name === 'sourcelab_csrf')?.value;
    if (!csrf) throw new Error('Missing session CSRF cookie');
    headers['X-CSRF-Token'] = csrf;
    async function create(path: string, data: Record<string, string>) {
      const response = await context.request.post(path, { headers, data });
      expect(response.status(), await response.text()).toBe(201);
      return await response.json() as { id: string };
    }
    const team = await create('/api/v1/teams', { name: 'Issue hierarchy', slug: username });
    const project = await create(`/api/v1/teams/${team.id}/projects`, { name: 'Core', slug: 'core' });
    const repo = await create(`/api/v1/projects/${project.id}/repos`, { slug: 'work', visibility: 'private' });
    const api = `/api/v1/repos/${repo.id}/issues`;
    const parent = await create(api, { title: 'Parent task', body: 'Parent issue.' });
    const child = await create(api, { title: 'Nested task', body: 'Child issue.' });
    const other = await create(api, { title: 'Unrelated task', body: 'Not the child.' });
    const issues = `/${username}/work/issues`;
    await page.setViewportSize({ width, height: 840 });
    await page.emulateMedia({ colorScheme });
    await page.goto(`${issues}/${parent.id}`);
    const relations = page.getByRole('region', { name: 'Issue relationships' });
    await expect(relations.getByText('No sub-issues yet.')).toBeVisible();
    const add = relations.getByRole('button', { name: 'Add sub-issue', exact: true });
    await add.press('Enter');
    const dialog = page.getByRole('dialog', { name: 'Add sub-issue' });
    await expect(dialog).toBeVisible();
    await page.keyboard.press('Escape');
    await expect(dialog).toBeHidden();
    await expect(add).toBeFocused();
    await add.press('Enter');
    await dialog.getByRole('searchbox', { name: 'Find an issue by title or description' }).fill('Nested task');
    await dialog.getByRole('button', { name: 'Search', exact: true }).click();
    await expect(dialog.getByRole('radio')).toHaveCount(1);
    await dialog.getByRole('radio', { name: '#2 Nested task', exact: true }).check();
    await dialog.getByRole('button', { name: 'Add sub-issue', exact: true }).click();
    const childLink = relations.getByRole('link', { name: '#2 Nested task', exact: true });
    await expect(childLink).toHaveAttribute('href', `${issues}/${child.id}`);
    await page.reload();
    await expect(childLink).toBeVisible();
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
    await childLink.click();
    await expect(relations.getByRole('link', { name: '#1 Parent task', exact: true })).toHaveAttribute('href', `${issues}/${parent.id}`);
    await relations.getByRole('button', { name: 'Remove parent issue', exact: true }).click();
    await expect(relations.getByText('No parent issue.')).toBeVisible();
    await relations.getByRole('button', { name: 'Set parent issue', exact: true }).click();
    const selectParent = page.getByRole('dialog', { name: 'Set parent issue' });
    await selectParent.getByRole('radio', { name: '#3 Unrelated task', exact: true }).check();
    await selectParent.getByRole('button', { name: 'Set parent issue', exact: true }).click();
    const newParentLink = relations.getByRole('link', { name: '#3 Unrelated task', exact: true });
    await expect(newParentLink).toHaveAttribute('href', `${issues}/${other.id}`);
    await newParentLink.click();
    await expect(childLink).toBeVisible();
    await relations.getByRole('button', { name: 'Remove sub-issue #2 Nested task' }).click();
    await expect(relations.getByText('No sub-issues yet.')).toBeVisible();
    const savedChild = await context.request.get(`${api}/${child.id}`);
    expect(savedChild.status()).toBe(200);
    expect(await savedChild.json()).toMatchObject({ state: 'open', number: 2 });
  });
}
