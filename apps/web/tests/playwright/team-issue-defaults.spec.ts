import { expect, test } from './fixture';

for (const [view, width, colorScheme] of [['desktop', 1440, 'light'], ['mobile', 390, 'dark']] as const) {
  test(`team owner can set and reset the issue default on ${view}`, async ({ browser, baseURL }, info) => {
    test.skip(info.project.name !== 'api', 'Requires a real SourceLab and native Lore server.');
    if (!baseURL) throw new Error('No SourceLab origin');
    const context = await browser.newContext({ baseURL, viewport: { width, height: 900 }, colorScheme });
    const outsider = await browser.newContext({ baseURL });
    try {
      const tag = Date.now().toString(36) + view;
      const actor = `issue-policy-${tag}`;
      for (const [session, username] of [[context, actor], [outsider, `issue-other-${tag}`]] as const) {
        const registration = await session.request.post('/api/v1/auth/register', {
          headers: { Origin: baseURL },
          data: { username, email: `${username}@example.test`, password: 'discardable-fixture-password' },
        });
        expect(registration.status()).toBe(201);
      }
      const token = (await context.cookies()).find(({ name }) => name === 'sourcelab_csrf')?.value;
      const headers = { Origin: baseURL, 'X-CSRF-Token': token ?? '' };
      const result = await context.request.post('/api/v1/teams', {
        headers, data: { slug: `issue-policy-${tag}`, name: 'Issue policy team' },
      });
      expect(result.status()).toBe(201);
      const team: { id: string } = await result.json();
      expect((await outsider.request.get(`/api/v1/teams/${team.id}/issue-defaults`)).status()).toBe(403);
      const page = await context.newPage();
      await page.goto(`/dashboard/directory?view=team&id=${team.id}`);
      await page.getByRole('button', { name: 'Repository creation', exact: true }).click();
      const chooser = page.getByLabel('Default issue setting');
      await expect(chooser).toHaveValue('inherit');
      await chooser.selectOption('disabled');
      await page.getByRole('button', { name: 'Save issue default' }).click();
      await expect(page.getByText('Effective team default: disabled.')).toBeVisible();
      await expect(page.getByRole('status').filter({ hasText: 'Team issue default saved.' })).toBeVisible();
      await page.reload();
      await page.getByRole('button', { name: 'Repository creation', exact: true }).click();
      await expect(chooser).toHaveValue('disabled');
      await chooser.selectOption('inherit');
      await page.getByRole('button', { name: 'Save issue default' }).click();
      await expect(page.getByText('Effective team default: enabled.')).toBeVisible();
      expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
    } finally {
      await context.close();
      await outsider.close();
    }
  });
}
