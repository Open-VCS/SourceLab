import { expect, test } from '@playwright/test';

const repoId = '00000000-0000-4000-8000-000000000040';
const ownerId = '00000000-0000-4000-8000-000000000042';
const repositoryPath = '/river/renderer';
const revision = '1'.repeat(64);
const projectId = '00000000-0000-4000-8000-000000000041';

test('About links to real repository resources and remains usable at desktop and mobile widths', async ({ page }) => {
  let canAdmin = true;
  let hasLicense = true;
  let metadata = { website: 'https://versionlab.example/forge', topics: ['lore', 'version-control'] };
  const repository = {
    id: repoId, project_id: projectId, owner: 'river', slug: 'renderer',
    description: 'Native Lore repository for the renderer and asset pipeline.',
    visibility: 'public', archived: false, issues_enabled: true, pulls_enabled: true,
    provisioning_state: 'active', lore_remote_name: 'river/renderer', lore_remote_url: null,
    created_at: '2026-12-01T00:00:00Z',
  };
  const path = `**/api/v1/repos/${repoId}`;
  await page.route('**/api/v1/auth/me', (route) => route.fulfill({ json: {
    user: { id: ownerId, username: 'river', email: 'river@example.test' },
  } }));
  await page.route('**/api/v1/instance', (route) => route.fulfill({ json: {
    name: 'VersionLab', allow_public_registration: true, default_repository_visibility: 'private',
  } }));
  await page.route('**/api/v1/user/work/recent', (route) => route.fulfill({ status: 204 }));
  await page.route(`**/api/v1/repos/by-path${repositoryPath}`, (route) =>
    route.fulfill({ json: { ...repository, ...metadata } }));
  await page.route(`${path}/permissions`, (route) => route.fulfill({ json: {
    can_view: true, can_write: canAdmin, can_admin: canAdmin, can_create_issue: true,
    archived: false, issues_enabled: true, pulls_enabled: true,
  } }));
  await page.route(`${path}/open-counts`, (route) => route.fulfill({ json: { open_issues: 1, open_pull_requests: 0 } }));
  await page.route(`${path}/branches`, (route) => route.fulfill({ json: { branches: [] } }));
  await page.route(`${path}/star`, (route) => route.fulfill({ json: { starred: true, count: 2 } }));
  await page.route(`${path}/history*`, (route) => route.fulfill({ json: {
    entries: [{ revision, summary: 'Document the renderer', author: 'river' }], has_more: false, total: 1,
  } }));
  await page.route(`${path}/readme*`, (route) => route.fulfill({ json: {
    content: '# Renderer\nWelcome to the renderer.', path: 'README.md', revision,
  } }));
  await page.route(`${path}/tree*`, (route) => route.fulfill({ json: {
    entries: [{ path: 'README.md', kind: 'file' }, { path: 'LICENSE.md', kind: hasLicense ? 'file' : 'dir' }], revision,
  } }));
  await page.route(`${path}/file*`, (route) => route.fulfill({ json: {
    revision, path: 'LICENSE.md', is_binary: false, content: 'MIT License\n', size: 12,
  } }));
  await page.route(`${path}/settings?*`, (route) => route.fulfill({ json: {
    repository: { ...repository, ...metadata }, owner: { id: ownerId, username: 'river' },
    collaborators: [], storage: { storage_bytes: 0, revision_count: 0, latest_revision: '', stats_available: false },
    default_branch_supported: false,
  } }));
  await page.route(path, async (route) => {
    if (route.request().method() === 'PATCH') {
      const patch: Partial<typeof metadata> = route.request().postDataJSON();
      metadata = { ...metadata, ...patch };
      await route.fulfill({ json: { ...repository, ...metadata } });
    } else {
      await route.fallback();
    }
  });

  await page.setViewportSize({ width: 1440, height: 920 });
  await page.goto(repositoryPath);
  const about = page.getByRole('complementary', { name: 'About' });
  await expect(about.getByText(repository.description)).toBeVisible({ timeout: 20_000 });
  await expect(about.getByRole('link', { name: 'versionlab.example/forge' })).toHaveAttribute('href', metadata.website);
  await expect(about.getByRole('list', { name: 'Topics' })).toHaveText('loreversion-control');
  await expect(about.getByRole('link', { name: 'README', exact: true })).toHaveAttribute('href', '#readme-heading');
  await expect(about.getByRole('link', { name: 'Activity 1 commit' })).toHaveAttribute('href', `${repositoryPath}/commits`);
  await expect(about.getByText('2 stars')).toBeVisible();
  await expect(about.getByRole('region', { name: 'Recent contributors' }).getByText('river')).toBeVisible();

  await page.setViewportSize({ width: 320, height: 780 });
  await expect(about).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(320);
  await about.getByRole('link', { name: 'License file' }).click();
  await expect(page).toHaveURL(new RegExp(`file=LICENSE.md&revision=${revision}`));
  await expect(page.getByText('MIT License', { exact: true })).toBeVisible();

  await about.getByRole('link', { name: 'Edit repository About' }).click();
  await expect(page.getByRole('heading', { name: 'General settings' })).toBeVisible();
  await page.getByRole('textbox', { name: 'Website' }).fill('https://new.example/project');
  await page.getByRole('textbox', { name: 'Topics' }).fill('renderer, docs');
  await page.getByRole('button', { name: 'Save general settings' }).click();
  await expect(page.getByText('Changes saved.')).toBeVisible();
  await page.getByRole('navigation', { name: 'Breadcrumb' }).getByRole('link', { name: 'renderer' }).click();
  await expect(about.getByRole('link', { name: 'new.example/project' })).toHaveAttribute('href', metadata.website);
  await expect(about.getByRole('list', { name: 'Topics' })).toHaveText('rendererdocs');

  canAdmin = false;
  hasLicense = false;
  await page.reload();
  await expect(about.getByRole('link', { name: 'README', exact: true })).toBeVisible();
  await expect(about.getByRole('link', { name: 'License file' })).toHaveCount(0);
  await expect(about.getByRole('link', { name: 'Edit repository About' })).toHaveCount(0);
});
