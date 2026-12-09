import { mkdirSync, writeFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { DatabaseSync } from 'node:sqlite';
import { expect, test } from '@playwright/test';

for (const [device, width, colorScheme] of [
  ['desktop', 1280, 'light'], ['mobile', 390, 'dark'],
] as const) {
  test(`real server: inspect tracked file types on ${device}`, async ({ browser, baseURL }, info) => {
    test.skip(info.project.name !== 'api', 'Requires disposable SourceLab with stock Lore.');
    const dbPath = process.env.SOURCELAB_USAGE_TEST_DATABASE;
    const workspaceRoot = process.env.SOURCELAB_USAGE_TEST_REPOSITORY_ROOT;
    if (!baseURL || !dbPath || !workspaceRoot) throw new Error('Configure the disposable Usage server database and workspace root.');
    const owner = await browser.newContext({ baseURL, viewport: { width, height: 900 }, colorScheme });
    const name = `usage-${device}-${Date.now().toString(36)}`;
    const slug = 'file-types';
    try {
      const register = await owner.request.post('/api/v1/auth/register', {
        headers: { Origin: baseURL },
        data: { username: name, email: `${name}@example.test`, password: 'disposable-usage-test-passphrase' },
      });
      expect(register.status()).toBe(201);
      const csrf = (await owner.cookies()).find(({ name }) => name === 'sourcelab_csrf')?.value;
      if (!csrf) throw new Error('Missing CSRF token after registering');
      const headers = { Origin: baseURL, 'X-CSRF-Token': csrf };
      async function create(path: string, data: object) {
        const response = await owner.request.post(path, { headers, data });
        expect(response.status(), await response.text()).toBe(201);
        return await response.json() as { id: string };
      }
      const org = await create('/api/v1/organisations', { name: 'Usage test', slug: name });
      const project = await create(`/api/v1/organisations/${org.id}/projects`, { name: 'Game', slug: 'game' });
      const repo = await create(`/api/v1/projects/${project.id}/repos`, { slug, visibility: 'private' });
      const db = new DatabaseSync(dbPath, { readOnly: true });
      const row = db.prepare('SELECT storage_id FROM repositories WHERE id=?').get(repo.id);
      db.close();
      if (typeof row?.storage_id !== 'string') throw new Error('Missing fixture workspace');

      const workspace = join(workspaceRoot, row.storage_id);
      const fixture = new Map<string, string>([
        ['Content/a.PNG', 'a'.repeat(1_024)], ['Content/b.png', 'b'.repeat(1_024)], ['LICENSE', 'x'.repeat(512)],
        ...Array.from({ length: 20 }, (_, index) => [`Content/test.type${String(index).padStart(2, '0')}`, 'x'] as const),
      ]);
      for (const [path, bytes] of fixture) {
        const dest = join(workspace, path);
        mkdirSync(dirname(dest), { recursive: true });
        writeFileSync(dest, bytes);
      }
      const commit = await owner.request.post(`/api/v1/repos/${repo.id}/commit`, {
        headers, data: { message: 'Fixture with mixed-case extensions and multiple pages', files: [...fixture.keys()] },
      });
      expect(commit.status(), await commit.text()).toBe(200);
      const page = await owner.newPage();
      const requests: string[] = [];
      page.on('request', (item) => {
        if (new URL(item.url()).pathname === `/api/v1/repos/${repo.id}/usage`) requests.push(item.url());
      });

      const initial = page.waitForResponse((response) =>
        new URL(response.url()).pathname === `/api/v1/repos/${repo.id}/usage`);
      const navigation = await page.goto(`/${name}/${slug}/usage`);
      expect(navigation?.status()).toBe(200);
      const measured = await initial;
      expect(measured.status(), await measured.text()).toBe(200);
      await expect(page.getByRole('rowheader', { name: 'Content/' })).toBeVisible();
      await expect(page.getByText('23 files', { exact: true })).toBeVisible();
      const revision = await page.getByRole('link', { name: /^[0-9a-f]{12}$/i }).getAttribute('title');
      await page.getByRole('button', { name: 'File types', exact: true }).click();
      const table = page.getByRole('table', { name: 'Tracked usage by file type' });
      const imageRow = table.getByRole('row').filter({ hasText: '.png' });
      await expect(imageRow.getByRole('cell').first()).toHaveText('2');
      await expect(imageRow.getByRole('cell', { name: '2 KiB' })).toBeVisible();
      await expect(imageRow.getByRole('cell', { name: '79.4%' })).toBeVisible();
      await expect(table.getByRole('rowheader', { name: 'No extension' })).toBeVisible();
      await expect(table.getByRole('row')).toHaveCount(21);
      await expect(page.getByText('Page 1 of 2 · 22 file types')).toBeVisible();
      expect(requests).toHaveLength(1);
      expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
      if (process.env.SOURCELAB_USAGE_EVIDENCE) {
        await page.screenshot({ path: `${process.env.SOURCELAB_USAGE_EVIDENCE}/file-types-${device}.png`, fullPage: true });
      }

      // Publish a new native tip while the first measurement is open. Its
      // second page must still use the old revision and group totals.
      writeFileSync(join(workspace, 'Content/new.webp'), 'new native tip');
      const pushed = await owner.request.post(`/api/v1/repos/${repo.id}/commit`, {
        headers, data: { message: 'Add a new type after the first measurement', files: ['Content/new.webp'] },
      });
      expect(pushed.status(), await pushed.text()).toBe(200);
      await page.getByRole('button', { name: 'Next', exact: true }).click();
      await expect(page.getByText('Page 2 of 2 · 22 file types')).toBeVisible();
      await expect(table.getByRole('rowheader', { name: '.type19' })).toBeVisible();
      await expect(table.getByRole('row')).toHaveCount(3);
      await expect(page.getByRole('link', { name: /^[0-9a-f]{12}$/i })).toHaveAttribute('title', revision ?? '');
      expect(new URL(requests[1] ?? baseURL).searchParams.get('page')).toBe('2');
      await page.getByRole('button', { name: 'Locations', exact: true }).click();
      await expect(page.getByRole('rowheader', { name: 'Content/' })).toBeVisible();
      expect(requests).toHaveLength(2);
      await page.getByRole('button', { name: 'File types', exact: true }).click();
      await page.getByRole('button', { name: 'Recalculate usage' }).click();
      await expect(page.getByText('Page 1 of 2 · 23 file types')).toBeVisible();
      await expect(page.getByText('24 files', { exact: true })).toBeVisible();
      await expect(page.getByRole('link', { name: /^[0-9a-f]{12}$/i })).not.toHaveAttribute('title', revision ?? '');
      expect(requests).toHaveLength(3);
      expect(new URL(requests[2] ?? baseURL).searchParams.has('measurement')).toBe(false);
    } finally {
      await owner.close();
    }
  });
}
