import { readFile } from 'node:fs/promises';
import { expect, test } from './fixture';

const id = '10000000-0000-4000-8000-000000000061';
const revision = 'd'.repeat(64);
const attachment = Buffer.from([1, 0, 255, 32, 90]);
for (const width of [390, 1440]) {
  test(`production surface downloads a pinned native wiki attachment at ${width}px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 850 });
    await page.route('**/api/v1/auth/me', (route) => route.fulfill({ json: {
      user: { id, username: 'river', email: 'river@example.test' },
    } }));
    await page.route('**/api/v1/instance', (route) => route.fulfill({ json: { name: 'SourceLab' } }));
    await page.route('**/api/v1/repos/by-path/river/studio', (route) => route.fulfill({ json: {
      id, project_id: id, owner: 'river', slug: 'studio', description: '', visibility: 'private',
      archived: false, issues_enabled: true, pulls_enabled: true, provisioning_state: 'active',
      lore_remote_name: 'river/studio', lore_remote_url: null, created_at: '2026-12-01T00:00:00Z',
    } }));
    await page.route(`**/api/v1/repos/${id}/permissions`, (route) => route.fulfill({ json: {
      can_view: true, can_write: false, can_admin: false, can_create_issue: false,
      archived: false, issues_enabled: true, pulls_enabled: true,
    } }));
    await page.route((url) => url.pathname === `/api/v1/repos/${id}/wiki`, (route) => route.fulfill({ json: {
      state: 'active', can_create: false, can_edit: false, can_manage: false, revision, lore_url: '',
      markdown: '# Reference\n\n[Reference archive](../assets/Kind%20Guide.bin)\n\n[Wiki home](../Home.md)',
      path: 'Guides/Details.md', pages: ['Guides/Details.md'],
    } }));
    let downloads = 0;
    await page.route((url) => url.pathname === `/api/v1/repos/${id}/wiki-attachment`, (route) => {
      downloads++;
      const params = new URL(route.request().url()).searchParams;
      expect(params.get('path')).toBe('assets/Kind Guide.bin');
      expect(params.get('revision')).toBe(revision);
      return route.fulfill({
        headers: { 'Content-Type': 'application/octet-stream', 'Content-Disposition': 'attachment; filename="Kind Guide.bin"' },
        body: attachment,
      });
    });
    await page.goto('/river/studio/wiki?page=Guides%2FDetails.md');
    const link = page.getByRole('link', { name: 'Reference archive', exact: true });
    await expect(link).toHaveAttribute('href', `/api/v1/repos/${id}/wiki-attachment?path=assets%2FKind+Guide.bin&revision=${revision}`);
    await expect(page.getByRole('link', { name: 'Wiki home', exact: true })).toHaveAttribute('href', '/river/studio/wiki');
    expect(downloads).toBe(0);
    const [file] = await Promise.all([page.waitForEvent('download'), link.click()]);
    expect(file.suggestedFilename()).toBe('Kind Guide.bin');
    expect(await readFile(await file.path())).toEqual(attachment);
    expect(downloads).toBe(1);
    await expect(page).toHaveURL(/wiki\?page=Guides%2FDetails.md$/);
  });
}
