import { expect, test, type BrowserContext } from '@playwright/test';

for (const [device, width, colorScheme] of [
  ['desktop', 1280, 'light'], ['mobile', 390, 'dark'],
] as const) {
  test(`real server: global Create team shortcut on ${device}`, async ({ browser, baseURL }, info) => {
    test.skip(info.project.name !== 'api', 'Requires a disposable SourceLab server with compiled frontend and stock Lore.');
    if (!baseURL) throw new Error('SourceLab URL is required');
    const origin = baseURL;
    const tag = `${Date.now().toString(36)}-${device}`;
    const owner = await browser.newContext({ baseURL, viewport: { width, height: 850 }, colorScheme });
    const guest = await browser.newContext({ baseURL, viewport: { width, height: 850 }, colorScheme });
    const anonymous = await browser.newContext({ baseURL });
    async function register(context: BrowserContext, username: string) {
      const result = await context.request.post('/api/v1/auth/register', {
        headers: { Origin: origin },
        data: { username, email: `${username}@example.test`, password: 'disposable-global-create-test-passphrase' },
      });
      expect(result.status()).toBe(201);
      const csrf = (await context.cookies()).find(({ name }) => name === 'sourcelab_csrf')?.value;
      if (!csrf) throw new Error('Expected CSRF cookie');
      return { Origin: origin, 'X-CSRF-Token': csrf };
    }
    try {
      const headers = await register(owner, `shortcut-owner-${tag}`);
      const guestName = `shortcut-guest-${tag}`;
      await register(guest, guestName);
      async function create(name: string, slug: string) {
        const result = await owner.request.post('/api/v1/organisations', { headers, data: { name, slug: `${slug}-${tag}` } });
        expect(result.status()).toBe(201);
        const { id } = await result.json() as { id: string };
        expect((await owner.request.post(`/api/v1/organisations/${id}/members`, {
          headers, data: { username: guestName, role: 'maintainer' },
        })).status()).toBe(201);
        return id;
      }
      const first = await create('Single Studio', 'single');
      const page = await owner.newPage();
      const menu = page.getByRole('button', { name: 'Create', exact: true });
      const teamItem = page.getByRole('menuitem', { name: 'New team', exact: true });
      const input = page.getByRole('textbox', { name: 'Team name', exact: true });
      const dialog = page.getByRole('dialog', { name: 'Choose an organisation' });
      const options = dialog.getByRole('combobox', { name: 'Organisation' });
      async function shortcut() {
        await menu.click();
        await teamItem.click();
      }
      async function select(id: string) {
        await options.selectOption(id);
        await dialog.getByRole('button', { name: 'Continue' }).click();
      }
      await page.goto('/dashboard');
      await shortcut();
      await expect(page.getByRole('heading', { name: 'Single Studio', exact: true })).toBeVisible();
      await expect(input).toBeFocused();
      await expect(dialog).toHaveCount(0);
      await expect(page).not.toHaveURL(/team=new/);
      await input.fill('Global Tools');
      await page.getByRole('button', { name: 'Create team', exact: true }).click();
      await expect(page.getByText('Created Global Tools.')).toBeVisible();

      const second = await create('Second Studio', 'second');
      await shortcut();
      await expect(dialog).toBeVisible();
      await expect(options).toBeFocused();
      await expect(dialog.getByRole('button', { name: 'Continue' })).toBeDisabled();
      expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
      await page.keyboard.press('Escape');
      await expect(dialog).toHaveCount(0);
      await expect(menu).toBeFocused();
      await shortcut();
      await select(second);
      await expect(page.getByRole('heading', { name: 'Second Studio', exact: true })).toBeVisible();
      await expect(input).toBeFocused();
      await expect(page).not.toHaveURL(/team=new/);
      await page.getByRole('button', { name: 'Cancel', exact: true }).click();
      await expect(input).toHaveCount(0);
      await shortcut();
      await select(second);
      await expect(input).toBeFocused();

      await shortcut();
      expect((await owner.request.delete(`/api/v1/organisations/${first}`, { headers })).status()).toBe(204);
      await select(first);
      await expect(page.getByRole('alert').filter({ hasText: /organisation/i })).toBeVisible();
      await expect(input).toHaveCount(0);

      const guestPage = await guest.newPage();
      await guestPage.goto('/dashboard');
      const filtered = guestPage.waitForResponse((response) => response.url().endsWith('/api/v1/organisations?ownership=owned'));
      await guestPage.getByRole('button', { name: 'Create', exact: true }).click();
      expect(await (await filtered).json()).toEqual([]);
      await expect(guestPage.getByRole('menuitem', { name: 'New team' })).toHaveCount(0);
      await guestPage.goto(`/dashboard/directory?view=organisation&id=${second}&team=new`);
      await expect(guestPage.getByRole('alert').filter({ hasText: 'Only current organisation owners' })).toBeVisible();
      await expect(guestPage.getByRole('textbox', { name: 'Team name' })).toHaveCount(0);
      const anonymousPage = await anonymous.newPage();
      await anonymousPage.goto('/');
      await expect(anonymousPage.getByRole('button', { name: 'Create', exact: true })).toHaveCount(0);
    } finally {
      await Promise.all([owner.close(), guest.close(), anonymous.close()]);
    }
  });
}
