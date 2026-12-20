import { expect, type Page, test } from './fixture';

const repoId = '00000000-0000-4000-8000-000000000042';
const location = '/river/studio';
const api = `**/api/v1/repos/${repoId}`;
const pin = 'a'.repeat(64);
const oldPin = 'b'.repeat(64);
const rootTitle = 'Root project documentation';
const folderTitle = 'Folder documentation';
const nestedTitle = 'Nested handbook';
const folderFile = { path: 'docs/readme.md', content: `# ${folderTitle}\n\n[Handbook](deeper/README.rst)`, revision: pin };

async function mockRepository(page: Page, holdFolder?: () => Promise<void>) {
  await page.route('**/api/v1/auth/me**', (route) => route.fulfill({ json: { user: {
    id: repoId, username: 'river', email: 'river@example.test',
  } } }));
  await page.route(`**/api/v1/repos/by-path${location}`, (route) => route.fulfill({ json: {
    id: repoId, project_id: repoId, owner: 'river', slug: 'studio', description: '', visibility: 'public',
    archived: false, issues_enabled: true, pulls_enabled: true, provisioning_state: 'active',
    lore_remote_name: 'river/studio', lore_remote_url: null, created_at: '2026-12-16T00:00:00Z',
  } }));
  await page.route(`${api}/permissions`, route => route.fulfill({ json: {
    can_view: true, can_write: false, can_admin: false, archived: false, issues_enabled: true, pulls_enabled: true,
  } }));
  await page.route(`${api}/history**`, route => route.fulfill({ json: { entries: [], has_more: false, total: 0 } }));
  const paths = new Map<string, string[]>([
    ['', ['docs/', 'no-readme/', 'README.md']],
    ['docs', ['docs/deeper/', 'docs/readme.md']],
    ['docs/deeper', ['docs/deeper/README.rst']],
    ['no-readme', ['no-readme/a.txt']],
  ]);
  await page.route(`${api}/tree**`, (route) => {
    const params = new URL(route.request().url()).searchParams;
    const revision = params.get('revision') || pin;
    const entries = (paths.get(params.get('path') ?? '') ?? []).map(path => ({
      path: path.replace(/\/$/, ''), kind: path.endsWith('/') ? 'dir' : 'file',
    }));
    return route.fulfill({ json: { entries, revision, verified_revision: revision } });
  });
  await page.route(`${api}/file**`, route => route.fulfill({ json: { ...folderFile, is_binary: false } }));
  await page.route(`${api}/readme**`, async (route) => {
    const params = new URL(route.request().url()).searchParams;
    const dir = params.get('path') || '';
    if (!dir) return route.fulfill({ json: { path: 'README.md', content: `# ${rootTitle}`, revision: params.get('revision') || pin } });
    expect(params.get('revision')).toBe(dir === 'docs/deeper' && route.request().frame().url().includes(oldPin) ? oldPin : pin);
    if (dir === 'docs') {
      await holdFolder?.();
      return route.fulfill({ json: folderFile });
    }
    if (dir === 'docs/deeper') return route.fulfill({ json: {
      path: 'docs/deeper/README.rst', content: `# ${nestedTitle}`, revision: params.get('revision'),
    } });
    return route.fulfill({ status: 404, json: { error: 'README not found' } });
  });
}

for (const width of [375, 1440]) {
  test.describe(`directory README at ${width}px`, () => {
    test.use({ hasTouch: width < 640 });
    test('shows only the browsed folder README and restores the root README', async ({ page }) => {
      await page.setViewportSize({ width, height: 850 });
      await mockRepository(page);
      await page.goto(location);
      const activate = (name: string) => {
        const row = page.getByRole('button', { name, exact: true });
        return width < 640 ? row.tap() : row.press('Enter');
      };
      const root = page.getByRole('heading', { name: rootTitle, exact: true });
      const docs = page.getByRole('heading', { name: folderTitle, exact: true });
      const nested = page.getByRole('heading', { name: nestedTitle, exact: true });
      await expect(root).toBeVisible();
      await activate('docs');
      await expect(root).toHaveCount(0);
      await expect(docs).toBeVisible();
      await expect(page.getByRole('link', { name: 'Handbook' })).toHaveAttribute('href', /file=docs%2Fdeeper%2FREADME.rst/);
      await activate('deeper');
      await expect(nested).toBeVisible();
      await expect(docs).toHaveCount(0);
      await expect(root).toHaveCount(0);
      await page.goBack();
      await expect(docs).toBeVisible();
      const openReadme = page.getByRole('link', { name: 'Open docs/readme.md' });
      await expect(openReadme).toHaveAttribute('href', /path=docs/);
      await openReadme.press('Enter');
      const back = page.getByRole('link', { name: 'Back to directory' });
      await expect(back).toBeVisible();
      await expect(page.getByRole('heading', { name: 'readme.md', exact: true })).toBeVisible();
      await back.press('Enter');
      await expect(docs).toBeVisible();
      await page.getByRole('navigation', { name: 'Repository path' }).getByRole('link', { name: 'studio' }).press('Enter');
      await expect(root).toBeVisible();
      await activate('no-readme');
      await expect(page.getByRole('button', { name: 'a.txt', exact: true })).toBeVisible();
      await expect(root).toHaveCount(0);
      await expect(docs).toHaveCount(0);
      await expect(page.getByRole('heading', { name: 'README.md', exact: true })).toHaveCount(0);
      await page.goBack();
      await expect(root).toBeVisible();
      await page.goto(`${location}?path=docs%2Fdeeper&revision=${oldPin}`);
      await expect(nested).toBeVisible();
      await expect(page.getByRole('link', { name: 'Open docs/deeper/README.rst' })).toHaveAttribute('href', new RegExp(oldPin));
    });
  });
}

test('navigation cannot show an older pending folder README after leaving', async ({ page }) => {
  let pending = false;
  const release = Promise.withResolvers<void>();
  const settled = Promise.withResolvers<void>();
  await mockRepository(page, async () => {
    pending = true;
    await release.promise;
    settled.resolve();
  });
  await page.goto(location);
  await page.getByRole('button', { name: 'docs', exact: true }).press('Enter');
  try {
    await expect.poll(() => pending).toBe(true);
    await expect(page.getByRole('heading', { name: rootTitle, exact: true })).toHaveCount(0);
    const cancelled = page.waitForEvent('requestfailed', { timeout: 5000, predicate: request => {
      const url = new URL(request.url());
      return url.pathname.endsWith('/readme') && url.searchParams.get('path') === 'docs';
    } });
    await page.getByRole('navigation', { name: 'Repository path' }).getByRole('link', { name: 'studio' }).press('Enter');
    expect((await cancelled).failure()?.errorText).toBe('net::ERR_ABORTED');
    await expect(page.getByRole('heading', { name: rootTitle, exact: true })).toBeVisible();
    await page.getByRole('button', { name: 'no-readme', exact: true }).press('Enter');
    await expect(page.getByRole('button', { name: 'a.txt', exact: true })).toBeVisible();
  } finally {
    release.resolve();
  }
  await settled.promise;
  await expect(page.getByRole('heading', { name: folderTitle, exact: true })).toHaveCount(0);
  await expect(page.getByRole('heading', { name: rootTitle, exact: true })).toHaveCount(0);
});
