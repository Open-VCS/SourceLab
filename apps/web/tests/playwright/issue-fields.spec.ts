import { expect, test } from './fixture';

for (const [width, colorScheme] of [[1440, 'light'], [390, 'dark']] as const) {
  test(`real server: define, set and preserve optional issue fields at ${width}px`, async ({ page, context, baseURL }, info) => {
    test.skip(info.project.name !== 'api', 'Requires a real SourceLab server and stock Lore.');
    if (!baseURL) throw new Error('SourceLab URL required');
    const username = `fields-${Date.now().toString(36)}-${width}`;
    const headers: Record<string, string> = { Origin: baseURL };
    const signup = await context.request.post('/api/v1/auth/register', {
      headers, data: { username, email: `${username}@example.test`, password: 'disposable-issue-fields-password' },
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
    const team = await create('/api/v1/teams', { name: 'Issue fields', slug: username });
    const project = await create(`/api/v1/teams/${team.id}/projects`, { name: 'Core', slug: 'core' });
    const repo = await create(`/api/v1/projects/${project.id}/repos`, { slug: 'work', visibility: 'private' });
    const issueAPI = `/api/v1/repos/${repo.id}/issues`;
    const issue = await create(issueAPI, { title: 'An existing issue', body: 'Keep this issue unchanged.' });
    const settingsURL = `/${username}/work/settings/issue-fields`;
    const issueURL = `/${username}/work/issues/${issue.id}`;
    const savedFields = `${issueAPI}/${issue.id}/fields`;
    const fieldValues = [
      ['Build note', 'text', 'Stock Lore issue'], ['Reproductions', 'integer', '0'],
      ['Verified', 'boolean', 'false'], ['Target date', 'date', '2028-02-29'], ['Platform', 'select', 'Windows'],
    ] as const;

    await page.setViewportSize({ width, height: 850 });
    await page.emulateMedia({ colorScheme });
    await page.goto(settingsURL);
    const settings = page.getByRole('region', { name: 'Issue fields', exact: true });
    await expect(settings.getByText('No custom issue fields have been defined.')).toBeVisible();
    for (const [name, kind] of fieldValues) {
      await settings.getByRole('button', { name: 'Add field', exact: true }).click();
      const form = settings.getByRole('form', { name: 'New issue field', exact: true });
      await form.getByLabel('Field name', { exact: true }).fill(name);
      await form.getByRole('combobox', { name: 'Field type', exact: true }).selectOption(kind);
      if (kind === 'select') {
        await form.getByRole('button', { name: 'Add choice', exact: true }).click();
        await form.getByLabel('Choice 1 label', { exact: true }).fill('Windows');
        await form.getByRole('button', { name: 'Add choice', exact: true }).click();
        await form.getByLabel('Choice 2 label', { exact: true }).fill('Linux');
      }
      await form.getByRole('button', { name: 'Save field definition', exact: true }).click();
      await expect(settings.getByRole('button', { name: `Edit ${name}`, exact: true })).toBeFocused();
    }
    await expect(settings.getByRole('list', { name: 'Saved issue fields' }).getByRole('listitem')).toHaveCount(5);
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);

    await page.goto(issueURL);
    const fields = page.getByRole('region', { name: 'Issue fields', exact: true });
    await expect(fields.getByText('Not set', { exact: true })).toHaveCount(5);
    for (const [name, kind, value] of fieldValues) {
      const edit = fields.getByRole('button', { name: `Edit ${name}`, exact: true });
      await edit.click();
      const input = fields.getByLabel(name, { exact: true });
      await expect(input).toBeFocused();
      if (kind === 'select') await input.selectOption({ label: value });
      else if (kind === 'boolean') await input.selectOption(value);
      else await input.fill(value);
      await fields.getByRole('button', { name: 'Save field', exact: true }).click();
      await expect(edit).toBeFocused();
    }
    await page.reload();
    for (const value of ['Stock Lore issue', '0', 'No', '2028-02-29', 'Windows']) {
      await expect(fields.getByText(value, { exact: true })).toBeVisible();
    }
    await page.goto(settingsURL);
    await settings.getByRole('button', { name: 'Edit Platform', exact: true }).click();
    const form = settings.getByRole('form', { name: 'Edit issue field', exact: true });
    await form.getByLabel('Archive choice 1', { exact: true }).check();
    await form.getByRole('button', { name: 'Save field definition', exact: true }).click();
    await expect(settings.getByText('Issue field saved.', { exact: true })).toBeVisible();

    await page.goto(issueURL);
    await expect(fields.getByText('Windows (archived choice)', { exact: true })).toBeVisible();
    await fields.getByRole('button', { name: 'Edit Platform', exact: true }).click();
    await expect(fields.getByRole('option', { name: 'Windows (archived choice)', exact: true })).toBeDisabled();
    await fields.getByRole('button', { name: 'Cancel', exact: true }).click();
    await fields.getByRole('button', { name: 'Edit Verified', exact: true }).click();
    await fields.getByRole('button', { name: 'Clear field', exact: true }).click();
    await expect(fields.getByText('Field cleared.', { exact: true })).toBeVisible();
    const saved = await context.request.get(savedFields);
    expect(saved.status(), await saved.text()).toBe(200);
    expect(await saved.json()).toMatchObject({ fields: expect.arrayContaining([
      expect.objectContaining({ definition: expect.objectContaining({ name: 'Verified' }), value: null, revision: 2 }),
      expect.objectContaining({ definition: expect.objectContaining({ name: 'Reproductions' }), value: 0, revision: 1 }),
    ]) });
    const unchanged = await context.request.get(`${issueAPI}/${issue.id}`);
    expect(unchanged.status()).toBe(200);
    expect(await unchanged.json()).toMatchObject({ title: 'An existing issue', state: 'open' });
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
  });
}
