import { expect, test } from '@playwright/test';

test('real app: user-owned managed repository limit is live and actionable', async ({ browser, baseURL }, info) => {
  test.skip(info.project.name !== 'api', 'Requires VersionLab with compiled frontend and stock Lore.');
  if (!baseURL) throw new Error('VersionLab URL required');
  const tag = Date.now().toString(36);
  const admin = await browser.newContext({ baseURL, viewport: { width: 1440, height: 900 }, colorScheme: 'light' });
  const member = await browser.newContext({ baseURL, viewport: { width: 390, height: 800 }, colorScheme: 'dark' });
  async function register(context: typeof admin, prefix: string) {
    const username = `${prefix}-${tag}`;
    const response = await context.request.post('/api/v1/auth/register', {
      headers: { Origin: baseURL ?? '' },
      data: { username, email: `${username}@example.test`, password: 'disposable-repository-quota-password' },
    });
    expect(response.status(), await response.text()).toBe(201);
    const token = (await context.cookies()).find(({ name }) => name === 'versionlab_csrf')?.value;
    if (!token || !baseURL) throw new Error('Missing CSRF token');
    return { Origin: baseURL, 'X-CSRF-Token': token };
  }
  try {
    await register(admin, 'quota-admin');
    const memberHeaders = await register(member, 'quota-member');
    const settings = await admin.newPage();
    await settings.goto('/admin/settings');
    const filter = settings.getByLabel('Find a setting');
    const limit = settings.getByLabel('User-owned managed repository limit', { exact: true });
    await filter.fill('user_owned_limit');
    await limit.fill('1');
    await settings.getByRole('button', { name: 'Save changes', exact: true }).click();
    await expect(settings.getByText('Configuration saved and applied.')).toBeVisible();
    const project = await member.request.get('/api/v1/user/default-project', { headers: memberHeaders });
    expect(project.status()).toBe(200);
    const { id } = await project.json() as { id: string };
    const endpoint = `/api/v1/projects/${id}/repos`;
    const first = await member.request.post(endpoint, { headers: memberHeaders, data: { slug: 'first-repo', visibility: 'private' } });
    expect(first.status(), await first.text()).toBe(201);
    const page = await member.newPage();
    await page.goto('/repositories/new');
    await page.getByRole('textbox', { name: 'Repository name *', exact: true }).fill('second-repo');
    const create = page.getByRole('button', { name: 'Create repository', exact: true });
    await create.click();
    await expect(page.getByText(/has reached the user-owned managed repository limit \(1\)/)).toBeVisible();
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(390);

    await limit.fill('0');
    await settings.getByRole('button', { name: 'Save changes', exact: true }).click();
    await expect(settings.getByText('Configuration saved and applied.')).toBeVisible();
    await create.click();
    await expect(page).toHaveURL(/\/second-repo/);
  } finally {
    await admin.close();
    await member.close();
  }
});
