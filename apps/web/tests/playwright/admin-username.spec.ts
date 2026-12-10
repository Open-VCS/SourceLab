import { execFileSync } from 'node:child_process';
import { mkdtempSync, readFileSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { expect, test } from '@playwright/test';

test('real server: sole admin rename preserves historic private links and native clone address', async ({ page, context, browser, baseURL }, info) => {
  test.skip(info.project.name !== 'api', 'Requires an isolated SourceLab API and stock Lore.');
  if (!baseURL) throw new Error('SourceLab URL is required');
  const origin = baseURL;
  const tag = Date.now().toString(36);
  const oldName = `owner-${tag}`;
  const nextName = `renamed-${tag}`;
  const pass = 'disposable-profile-rename-password';
  const email = `${oldName}@example.test`;
  const slug = 'private-renderer';
  const headers = async () => {
    const csrf = (await context.cookies()).find((cookie) => cookie.name === 'sourcelab_csrf')?.value;
    return { Origin: origin, ...(csrf ? { 'X-CSRF-Token': csrf } : {}) };
  };
  async function create<T>(path: string, data: Record<string, unknown>) {
    const response = await context.request.post(path, { headers: await headers(), data });
    expect(response.status()).toBe(201);
    return await response.json() as T;
  }
  const account = await create<{ user: { id: string; is_admin: boolean } }>('/api/v1/auth/register', { username: oldName, email, password: pass });
  test.skip(!account.user.is_admin, 'Run independently against a fresh fixture so the account is sole administrator.');
  const org = await create<{ id: string }>('/api/v1/organisations', { slug: `fixture-${tag}`, name: 'Rename fixture' });
  const project = await create<{ id: string }>(`/api/v1/organisations/${org.id}/projects`, { slug: 'renderer', name: 'Renderer' });
  const installed = await create<{ id: string; lore_remote_name: string; lore_remote_url: string }>(`/api/v1/projects/${project.id}/repos`, { slug, visibility: 'private', initialize_readme: true });
  expect(installed.lore_remote_name).toBe(`${oldName}/${slug}`);
  const token = await create<{ token: string }>('/api/v1/auth/lore-tokens', { name: 'Rename fixture token', scopes: 'lore:read', expires_in_days: 30 });
  const work = mkdtempSync(join(tmpdir(), 'sourcelab-admin-rename-'));
  function clone(before: boolean) {
    const lore = process.env.SOURCELAB_RENAME_TEST_LORE_BIN;
    if (!lore) return;
    const target = join(work, before ? 'before' : 'after');
    const options = {
      cwd: work, env: { ...process.env, HOME: work, XDG_CONFIG_HOME: join(work, 'config'), XDG_DATA_HOME: join(work, 'share'), LORE_TOKEN: '', LORE_ACCESS_TOKEN: '', LORE_IDENTITY_TOKEN: '' },
      stdio: 'pipe' as const, timeout: 22_000,
    };
    if (before) execFileSync(lore, ['auth', 'login', installed.lore_remote_url, '--token-type', 'lore', '--auth-url', origin, '--no-browser', '--non-interactive'], {
      ...options, env: { ...options.env, LORE_TOKEN: token.token },
    });
    execFileSync(lore, ['--non-interactive', '--no-pager', 'clone', installed.lore_remote_url, target], options);
    expect(readFileSync(join(target, 'README.md'), 'utf8')).toContain(slug);
  }
  const anonymous = await browser.newContext({ baseURL });
  try {
    clone(true);
    const profile = await context.request.put('/api/v1/user/profile', { headers: await headers(), data: { published: true, display_name: 'Fixture renderer owner', bio: '', readme: '' } });
    expect(profile.status()).toBe(200);
    const oldProfile = `/users/${oldName}/profile`;
    const oldRepoLookup = `/api/v1/repos/by-path/${oldName}/${slug}`;
    expect((await anonymous.request.get(oldRepoLookup)).status()).toBe(404);
    await page.goto('/admin/users');
    await page.getByRole('button', { name: 'Change username', exact: true }).click();
    const dialog = page.getByRole('dialog', { name: 'Account security' });
    await dialog.getByLabel('Security action').selectOption('username');
    await dialog.getByLabel('New username').fill(nextName);
    await dialog.getByLabel('Your administrator password').fill(pass);
    await dialog.getByRole('checkbox', { name: /Confirm this security change/ }).check();
    await dialog.getByRole('button', { name: 'Apply security change' }).click();
    await expect(page.getByText(`@${oldName}: Username changed.`, { exact: true })).toBeVisible();

    const check = await context.request.get(oldRepoLookup);
    expect(check.status()).toBe(200);
    const canonical = await check.json() as { id: string; owner: string; lore_remote_name: string; lore_remote_url: string };
    expect(canonical).toMatchObject({ id: installed.id, owner: nextName, lore_remote_name: installed.lore_remote_name, lore_remote_url: installed.lore_remote_url });
    expect((await anonymous.request.get(oldRepoLookup)).status()).toBe(404);
    await page.setViewportSize({ width: 390, height: 850 });
    await page.goto(`/${oldName}/${slug}/branches?kept=1#top`);
    await expect(page).toHaveURL(new RegExp(`/${nextName}/${slug}/branches\\?kept=1#top$`));
    await expect(page.getByRole('heading', { name: 'Branches', exact: true })).toBeVisible();
    const guest = await anonymous.newPage();
    await guest.goto(oldProfile);
    await expect(guest).toHaveURL(new RegExp(`/users/${nextName}/profile$`));
    await expect(guest.getByRole('heading', { name: 'Fixture renderer owner' })).toBeVisible();
    await expect(guest.getByText(slug, { exact: true })).toHaveCount(0);
    const hidden = await context.request.put('/api/v1/user/profile', { headers: await headers(), data: { published: false } });
    expect(hidden.status()).toBe(200);
    expect((await anonymous.request.get(`/api/v1${oldProfile}`)).status()).toBe(404);
    clone(false);
  } finally {
    await anonymous.close();
    rmSync(work, { recursive: true, force: true });
  }
});
