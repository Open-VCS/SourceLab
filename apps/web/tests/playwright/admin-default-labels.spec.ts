import { expect, test } from '@playwright/test';

test('real app: instance default labels seed only future repositories', async ({ browser, baseURL }, info) => {
  test.skip(info.project.name !== 'api', 'Requires the compiled SourceLab server and stock Lore.');
  if (!baseURL) throw new Error('SourceLab URL required');
  const suffix = Date.now().toString(36);
  const owner = await browser.newContext({ baseURL, viewport: { width: 1280, height: 800 }, colorScheme: 'light' });
  const member = await browser.newContext({ baseURL, viewport: { width: 390, height: 844 }, colorScheme: 'dark' });
  const register = async (context: typeof owner, prefix: string) => {
    const name = `${prefix}-${suffix}`;
    const result = await context.request.post('/api/v1/auth/register', {
      headers: { Origin: baseURL },
      data: { username: name, email: `${name}@example.test`, password: 'disposable-default-labels-test-passphrase' },
    });
    expect(result.status(), (await result.text())).toBe(201);
    const csrf = (await context.cookies()).find(({ name }) => name === 'sourcelab_csrf')?.value;
    if (!csrf) throw new Error('Missing CSRF token');
    return { Origin: baseURL, 'X-CSRF-Token': csrf };
  };
  try {
    const headers = await register(owner, 'labelsadmin');
    const memberHeaders = await register(member, 'labelsmember');
    const adminPath = '/api/v1/admin/default-labels';
    expect((await member.request.get(adminPath)).status()).toBe(403);
    expect((await member.request.post(adminPath, { headers: memberHeaders, data: { name: 'Denied', color: '#123456' } })).status()).toBe(403);
    const create = async (path: string, data: object) => {
      const res = await owner.request.post(path, { headers, data });
      expect(res.status(), `${path}: ${await res.text()}`).toBe(201);
      return await res.json() as { id: string };
    };
    const org = await create('/api/v1/organisations', { name: 'Label lab', slug: `lab-${suffix}` });
    const project = await create(`/api/v1/organisations/${org.id}/projects`, { name: 'Tools', slug: 'tools' });
    const createRepo = (slug: string) => create(`/api/v1/projects/${project.id}/repos`, { slug, visibility: 'private' });
    const readLabels = async (id: string) => {
      const response = await owner.request.get(`/api/v1/repos/${id}/labels`);
      expect(response.status()).toBe(200);
      return response.json() as Promise<Array<{ id: string; name: string }>>;
    };
    const old = await createRepo('before');
    const page = await owner.newPage();
    await page.goto('/admin/repositories');
    await page.getByRole('link', { name: 'Default labels' }).click();
    await expect(page.getByText('No default labels yet.')).toBeVisible();
    await page.getByRole('button', { name: 'New label' }).click();
    await expect(page.getByLabel('Name', { exact: true })).toBeFocused();
    await page.getByLabel('Name', { exact: true }).fill('Build failure');
    await page.getByLabel('Description').fill('Build and packaging regression');
    await page.getByRole('button', { name: 'Save label' }).click();
    await expect(page.getByText('Default label created.')).toBeVisible();
    const first = await createRepo('after');
    expect(await readLabels(old.id)).toEqual([]);
    const labels = await readLabels(first.id);
    expect(labels).toHaveLength(1);
    expect(labels[0]?.name).toBe('Build failure');

    await page.setViewportSize({ width: 390, height: 844 });
    await page.emulateMedia({ colorScheme: 'dark' });
    await page.getByRole('button', { name: 'Edit Build failure' }).click();
    await page.getByLabel('Name', { exact: true }).fill('Pipeline failure');
    await page.getByRole('button', { name: 'Save label' }).click();
    await expect(page.getByText('Pipeline failure', { exact: true })).toBeVisible();
    const second = await createRepo('edited');
    expect((await readLabels(second.id))[0]?.name).toBe('Pipeline failure');
    expect(await readLabels(first.id)).toEqual(labels);
    await page.getByRole('button', { name: 'Remove Pipeline failure' }).click();
    await page.getByRole('button', { name: 'Remove default label', exact: true }).click();
    await expect(page.getByText('No default labels yet.')).toBeVisible();
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(390);
    const third = await createRepo('removed');
    expect(await readLabels(third.id)).toEqual([]);
    expect(await readLabels(first.id)).toEqual(labels);
  } finally {
    await owner.close();
    await member.close();
  }
});
