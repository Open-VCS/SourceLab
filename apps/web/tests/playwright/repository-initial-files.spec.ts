import { expect, test } from '@playwright/test';

for (const [width, colorScheme, useReadme, license] of [
  [1280, 'light', false, ''],
  [390, 'dark', true, ''],
  [1280, 'light', false, 'MIT'],
  [390, 'dark', true, 'Apache-2.0'],
] as const) {
  test(`repository initialization at ${width}px: README ${useReadme}, license ${license || 'none'}`, async ({ browser, baseURL }, info) => {
    test.skip(info.project.name !== 'api', 'Requires disposable VersionLab with official Lore.');
    if (!baseURL) throw new Error('VersionLab URL is required');
    const context = await browser.newContext({ baseURL, viewport: { width, height: 900 }, colorScheme });
    const username = `initializer-${Date.now().toString(36)}`;
    try {
      const registered = await context.request.post('/api/v1/auth/register', {
        headers: { Origin: baseURL },
        data: { username, email: `${username}@example.test`, password: 'disposable-initial-files-passphrase' },
      });
      expect(registered.status()).toBe(201);
      const page = await context.newPage();
      await page.goto('/repositories/new');
      const readme = page.getByRole('checkbox', { name: /Add a README/ });
      const licenses = page.getByRole('combobox', { name: 'License', exact: true });
      await expect(readme).not.toBeChecked();
      await expect(licenses).toHaveValue('');
      if (useReadme) await readme.check();
      if (license) await licenses.selectOption(license);
      await page.getByRole('textbox', { name: /^Repository name/ }).fill('Game Assets');
      await page.getByRole('textbox', { name: /^Description/ }).fill('Initial files browser test.');
      expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
      const response = page.waitForResponse((r) => r.request().method() === 'POST' && /\/projects\/[^/]+\/repos$/.test(r.url()));
      await page.getByRole('button', { name: 'Create repository', exact: true }).click();
      const result = await response;
      expect(result.status(), await result.text()).toBe(201);
      const { id } = await result.json() as { id: string };
      await expect(page).toHaveURL(new RegExp(`/${username}/game-assets$`));

      if (useReadme || license) {
        const tree = await context.request.get(`/api/v1/repos/${id}/tree`);
        expect(tree.status()).toBe(200);
        const { entries } = await tree.json() as { entries: Array<{ path: string }> };
        expect(entries.map((entry) => entry.path).sort()).toEqual([
          ...(license ? ['LICENSE'] : []), ...(useReadme ? ['README.md'] : []),
        ]);
      }
      if (useReadme) {
        const raw = await context.request.get(`/api/v1/repos/${id}/raw?path=README.md`);
        expect(raw.status()).toBe(200);
        expect(await raw.text()).toBe('# game-assets\n\nInitial files browser test.\n');
      }
      if (license) {
        const raw = await context.request.get(`/api/v1/repos/${id}/raw?path=LICENSE`);
        expect(raw.status()).toBe(200);
        const text = await raw.text();
        if (license === 'MIT') {
          expect(text).toContain('MIT License');
          expect(text).toMatch(new RegExp(`Copyright \\(c\\) [0-9]{4} ${username}`));
        } else {
          expect(text).toContain('Apache License');
          expect(text).toContain('Version 2.0, January 2004');
        }
      }
      const history = await context.request.get(`/api/v1/repos/${id}/history`);
      if (useReadme || license) {
        expect(history.status()).toBe(200);
        const { entries } = await history.json() as { entries: Array<{ summary: string }> };
        expect(entries.map((entry) => entry.summary)).toEqual(['Initialize repository']);
      } else {
        const branches = await context.request.get(`/api/v1/repos/${id}/branches`);
        expect(branches.status()).toBe(200);
        const { branches: entries } = await branches.json() as { branches: Array<{ revision: string }> };
        expect(entries.every(({ revision }) => !revision || /^0+$/.test(revision))).toBe(true);
      }
    } finally {
      await context.close();
    }
  });
}
