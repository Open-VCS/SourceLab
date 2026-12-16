import { expect, test } from './fixture';

const id = '10000000-0000-4000-8000-000000000061';
const revision = 'd'.repeat(64);
const base = '/river/studio/wiki';
const target = 'Operations/Linux Release Troubleshooting.md';
const pages = [
  ...Array.from({ length: 32 }, (_, i) => `Guides/Build Systems/Release Checklist ${i + 1}.md`),
  target,
];

for (const width of [320, 390, 1440]) {
  test(`production surface: a long wiki index leaves the document visible at ${width}px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 850 });
    await page.emulateMedia({ colorScheme: width === 390 ? 'dark' : 'light' });
    await page.route('**/api/v1/auth/me', (route) => route.fulfill({ status: 401, json: { error: 'Not signed in' } }));
    await page.route('**/api/v1/instance', (route) => route.fulfill({ json: { name: 'SourceLab' } }));
    await page.route('**/api/v1/repos/by-path/river/studio', (route) => route.fulfill({ json: {
      id, project_id: id, owner: 'river', slug: 'studio', description: '', visibility: 'public',
      archived: false, issues_enabled: true, pulls_enabled: true, provisioning_state: 'active',
      lore_remote_name: 'river/studio', lore_remote_url: null, created_at: '2026-12-01T00:00:00Z',
    } }));
    await page.route(`**/api/v1/repos/${id}/permissions`, (route) => route.fulfill({ json: {
      can_view: true, can_write: false, can_admin: false, archived: false, issues_enabled: true, pulls_enabled: true,
    } }));
    await page.route((url) => url.pathname === `/api/v1/repos/${id}/wiki`, (route) => {
      const path = new URL(route.request().url()).searchParams.get('page') ?? 'Home.md';
      return route.fulfill({ json: {
        state: 'active', can_create: false, can_edit: false, can_manage: false, revision, lore_url: '',
        markdown: path === target
          ? '# Linux release help\n\n[Jump to verification](#verify)\n\n' + Array.from({ length: 35 }, (_, i) => `Step ${i + 1}: read the diagnostic output.`).join('\n\n') + '\n\n## Verify\n\n[Return to the handbook](../Home.md)'
          : '# Studio handbook\n\n[Release troubleshooting](Operations/Linux%20Release%20Troubleshooting.md#verify)',
        path, pages,
      } });
    });
    await page.goto(base);
    const handbook = page.getByRole('heading', { name: 'Studio handbook' });
    await expect(handbook).toBeInViewport();
    const disclosure = page.getByText('Browse wiki pages (34)', { exact: true });
    const filter = page.getByRole('searchbox', { name: 'Filter wiki pages' });
    const index = page.getByRole('navigation', { name: 'Wiki pages' });
    await expect(disclosure).toBeInViewport();
    await expect(index).toBeHidden();
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);

    await disclosure.press('Enter');
    await expect(index.getByRole('link', { name: 'Home', exact: true })).toHaveAttribute('aria-current', 'page');
    await disclosure.press('Tab');
    await expect(filter).toBeFocused();
    await filter.fill('linux TROUBLE');
    await expect(index.getByRole('link')).toHaveCount(1);
    const result = index.getByRole('link', { name: 'Operations/Linux Release Troubleshooting', exact: true });
    await filter.press('Tab');
    await expect(result).toBeFocused();
    await result.press('Enter');

    const verification = page.getByRole('heading', { name: 'Verify', exact: true });
    const articleTitle = page.getByRole('heading', { name: 'Linux release help', exact: true });
    const query = new URLSearchParams({ page: target });
    await expect(page).toHaveURL((url) => url.pathname === base && url.search === `?${query}` && !url.hash);
    await expect(articleTitle).toBeInViewport();
    await expect(index).toBeHidden();
    await disclosure.press('Enter');
    await filter.fill('');
    await expect(index.getByRole('link', { name: 'Operations/Linux Release Troubleshooting', exact: true })).toHaveAttribute('aria-current', 'page');
    await disclosure.press('Enter');

    await page.getByRole('link', { name: 'Jump to verification', exact: true }).click();
    await expect(verification).toBeInViewport();
    const returnLink = page.getByRole('link', { name: 'Return to the handbook', exact: true });
    await returnLink.press('Enter');
    await expect(handbook).toBeInViewport();
    await expect(page).toHaveURL((url) => url.pathname === base && !url.search && !url.hash);
    await expect(index).toBeHidden();

    const crossPage = page.getByRole('link', { name: 'Release troubleshooting', exact: true });
    await expect(crossPage).toHaveAttribute('href', `${base}?${query}#verify`);
    await crossPage.click();
    await expect(verification).toHaveAttribute('id', /-heading-verify$/);
    await expect(verification).toBeInViewport();
  });
}
