import type { Page } from '@playwright/test';
import { expect, test } from './fixture';

const user = { id: '00000000-0000-4000-8000-000000000081', username: 'river', email: 'river@example.test' };
const project = '00000000-0000-4000-8000-000000000082';
const sourceID = '00000000-0000-4000-8000-000000000083';
const pin = {
  repository_id: sourceID, native_id: 'a'.repeat(32), generation: '00000000-0000-4000-8000-000000000084',
  branch: 'b'.repeat(32), revision: 'c'.repeat(64),
};
const templateURL = `**/api/v1/repos/${sourceID}/template`;

async function mockRepositoryCreation(page: Page): Promise<void> {
  await page.route('**/api/v1/auth/me', (route) => route.fulfill({ json: { user } }));
  await page.route('**/api/v1/instance', (route) => route.fulfill({ json: {
    name: 'SourceLab', allow_public_registration: true, default_repository_visibility: 'private',
  } }));
  await page.route('**/api/v1/user/repository-destinations', (route) => route.fulfill({ json: [{
    id: project, team_id: '00000000-0000-4000-8000-000000000085', name: 'Default Project',
    team_name: 'River', team_slug: 'river', personal_default: true, slug: 'default', created_at: '2026-01-01T00:00:00Z',
  }] }));
}

for (const width of [390, 1440]) {
  test(`production surface: create from an exact shared template at ${width}px`, async ({ page, context, baseURL }, info) => {
    test.skip(info.project.name !== 'preview', 'Exercises the template UI request contract.');
    if (!baseURL) throw Error('Preview URL is required');
    await page.setViewportSize({ width, height: 850 });
    await context.addCookies([{ name: 'sourcelab_csrf', value: 'template-fixture', url: baseURL }]);
    await mockRepositoryCreation(page);
    let templateAvailable = false;
    await page.route(templateURL, (route) => templateAvailable
      ? route.fulfill({ json: { ...pin, owner: 'studio', slug: 'starter' } })
      : route.fulfill({ status: 404, json: { error: 'shared repository template not found' } }));
    let createAttempts = 0;
    await page.route(`**/api/v1/projects/${project}/repos`, (route) => {
      createAttempts++;
      expect(route.request().headers()['x-csrf-token']).toBe('template-fixture');
      expect(route.request().postDataJSON()).toEqual({
        slug: 'copy', visibility: 'private', description: '', template: pin,
      });
      return route.fulfill({ status: 409, json: { error: 'repository template sharing changed; refresh before trying again' } });
    });
    await page.goto(`/repositories/new?template=${sourceID}`);
    await page.getByRole('textbox', { name: /^Repository name/ }).fill('copy');
    const create = page.getByRole('button', { name: 'Create repository', exact: true });
    await expect(page.getByRole('alert')).toHaveText('shared repository template not found');
    await expect(create).toBeDisabled();
    templateAvailable = true;
    await page.getByRole('button', { name: 'Reload template' }).click();
    await expect(page.getByRole('link', { name: 'studio/starter' })).toBeVisible();
    await expect(page.getByText(pin.revision.slice(0, 12), { exact: true })).toBeVisible();
    await expect(page.getByRole('checkbox', { name: /Add a README/ })).toHaveCount(0);
    await expect(page.getByRole('combobox', { name: 'License' })).toHaveCount(0);
    await create.click();
    await expect(page.getByRole('alert')).toContainText('repository template sharing changed');
    expect(createAttempts).toBe(1);
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
  });
}

test('New repository searches and pages templates without losing the current form', async ({ page, context, baseURL }, info) => {
  test.skip(info.project.name !== 'preview', 'Exercises the picker request contract.');
  if (!baseURL) throw Error('Preview URL is required');
  await mockRepositoryCreation(page);
  await context.addCookies([{ name: 'sourcelab_csrf', value: 'template-fixture', url: baseURL }]);
  const cursor = 'next/00000000-0000-4000-8000-000000000086';
  const queries: Array<[string | null, string | null]> = [];
  let live = false;
  await page.route('**/api/v1/repository-templates?*', (route) => {
    const params = new URL(route.request().url()).searchParams;
    queries.push([params.get('q'), params.get('after')]);
    return route.fulfill({
      json: params.get('q') === 'studio/starter'
        ? params.get('after') === cursor
          ? { items: [{ id: sourceID, owner: 'studio', slug: 'starter' }], next_after: null }
          : { items: [], next_after: cursor }
        : { items: [], next_after: null },
    });
  });
  await page.route(templateURL, (route) => live
    ? route.fulfill({ json: { ...pin, owner: 'studio', slug: 'starter' } })
    : route.fulfill({ status: 404, json: { error: 'shared repository template not found' } }));
  await page.goto('/repositories/new');
  const name = page.getByRole('textbox', { name: /^Repository name/ });
  const browse = page.getByRole('button', { name: 'Browse templates' });
  const create = page.getByRole('button', { name: 'Create repository', exact: true });
  await name.fill('keep this draft');
  await expect(create).toBeEnabled();
  expect(queries).toEqual([]);
  await browse.click();
  const dialog = page.getByRole('dialog', { name: 'Choose a repository template' });
  const search = dialog.getByRole('searchbox', { name: 'Search public templates' });
  await expect(search).toBeFocused();
  await expect(dialog.getByText('No shared public templates are available.')).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(browse).toBeFocused();
  await browse.click();
  await expect(dialog.getByText('No shared public templates are available.')).toBeVisible();
  await search.fill('studio/starter');
  await search.press('Enter');
  await expect(dialog.getByText('No templates on this page.')).toBeVisible();
  await expect(dialog.getByRole('button', { name: 'Next' })).toBeEnabled();
  await dialog.getByRole('button', { name: 'Next' }).click();
  await expect(dialog.getByText('Page 2')).toBeVisible();
  await dialog.getByRole('button', { name: 'Previous' }).click();
  await expect(dialog.getByText('Page 1')).toBeVisible();
  await dialog.getByRole('button', { name: 'Next' }).click();
  await dialog.getByRole('button', { name: 'studio/starter', exact: true }).click();
  await expect(dialog).toHaveCount(0);
  await expect(page.getByRole('alert')).toHaveText('shared repository template not found');
  await expect(create).toBeDisabled();
  expect(queries).toEqual([['', null], ['', null], ['studio/starter', null], ['studio/starter', cursor], ['studio/starter', null], ['studio/starter', cursor]]);
  live = true;
  await page.getByRole('button', { name: 'Reload template' }).click();
  await expect(page.getByRole('link', { name: 'studio/starter' })).toBeVisible();
  await expect(create).toBeEnabled();
  await expect(page.getByRole('checkbox', { name: /^Add a README/ })).toHaveCount(0);
  await page.getByRole('button', { name: 'Create without this template' }).click();
  await expect(name).toHaveValue('keep this draft');
  await expect(page.getByRole('checkbox', { name: /^Add a README/ })).toBeVisible();
  await expect(create).toBeEnabled();
});

test('production surface: repository administration saves explicit template consent with its current generation', async ({ page, context, baseURL }, info) => {
  test.skip(info.project.name !== 'preview', 'Exercises the template settings request contract.');
  if (!baseURL) throw Error('Preview URL is required');
  await context.addCookies([{ name: 'sourcelab_csrf', value: 'template-fixture', url: baseURL }]);
  const source = {
    id: sourceID, project_id: project, owner: 'river', slug: 'starter', description: 'Template example',
    visibility: 'public', archived: false, issues_enabled: true, pulls_enabled: true, provisioning_state: 'active',
    lore_remote_name: 'river/starter', lore_remote_url: 'lores://example.test/river/starter', created_at: '2026-01-01T00:00:00Z',
  };
  const repo = `**/api/v1/repos/${sourceID}`;
  await page.route('**/api/v1/auth/me', (route) => route.fulfill({ json: { user } }));
  await page.route('**/api/v1/instance', (route) => route.fulfill({ json: {
    name: 'SourceLab', allow_public_registration: true, default_repository_visibility: 'private',
  } }));
  await page.route('**/api/v1/repos/by-path/river/starter', (route) => route.fulfill({ json: source }));
  await page.route(`${repo}/permissions`, (route) => route.fulfill({ json: {
    can_view: true, can_admin: true, can_write: true, can_create_issue: true, archived: false, issues_enabled: true, pulls_enabled: true,
  } }));
  await page.route(`${repo}/open-counts`, (route) => route.fulfill({ json: { open_issues: 0, open_pull_requests: 0 } }));
  await page.route(`${repo}/settings*`, (route) => route.fulfill({ json: {
    repository: source, owner: user, collaborators: [], default_branch_supported: true,
    storage: { storage_bytes: 0, revision_count: 0, latest_revision: '', stats_available: false },
  } }));
  let generation = '';
  let saves = 0;
  await page.route(`${templateURL}-sharing`, (route) => {
    if (route.request().method() === 'PUT') {
      expect(route.request().headers()['x-csrf-token']).toBe('template-fixture');
      expect(route.request().postDataJSON()).toEqual({ enabled: !generation, generation });
      generation = generation ? '' : pin.generation;
      saves++;
    }
    return route.fulfill({ json: { enabled: Boolean(generation), generation, available: true, read_only: false } });
  });
  await page.goto('/river/starter/settings');
  const consent = page.getByRole('checkbox', { name: 'Share as a template' });
  const save = page.getByRole('button', { name: 'Save template sharing' });
  await expect(consent).not.toBeChecked();
  await expect(save).toBeDisabled();
  await consent.check();
  await save.click();
  await expect(save).toBeDisabled();
  await page.reload();
  await expect(consent).toBeChecked();
  await consent.uncheck();
  await save.click();
  await expect(save).toBeDisabled();
  expect(saves).toBe(2);
});

for (const width of [390, 1440]) {
  test(`signed SourceLab shares and copies a Lore template end to end at ${width}px`, async ({ browser, baseURL }, info) => {
    test.skip(info.project.name !== 'api', 'Requires disposable SourceLab with its stock Lore authorization callback.');
    if (!baseURL) throw Error('SourceLab URL is required');
    const origin = baseURL;
    const ownerContext = await browser.newContext({ baseURL, viewport: { width, height: 900 } });
    const visitorContext = await browser.newContext({ baseURL, viewport: { width, height: 900 } });
    const tag = `${Date.now().toString(36)}-${width}`;
    const owner = `template-owner-${tag}`, visitor = `template-reader-${tag}`;
    const description = 'A pinned template starter.';
    async function register(ctx: typeof ownerContext, name: string) {
      const result = await ctx.request.post('/api/v1/auth/register', {
        headers: { Origin: origin },
        data: { username: name, email: `${name}@example.test`, password: 'disposable-template-test-passphrase' },
      });
      expect(result.status(), await result.text()).toBe(201);
      const csrf = (await ctx.cookies()).find((cookie) => cookie.name === 'sourcelab_csrf')?.value;
      if (!csrf) throw Error('Expected a CSRF cookie.');
      return { Origin: origin, 'X-CSRF-Token': csrf };
    }
    try {
      const headers = await register(ownerContext, owner);
      await register(visitorContext, visitor);
      const destinations = await ownerContext.request.get('/api/v1/user/repository-destinations');
      expect(destinations.ok(), await destinations.text()).toBe(true);
      const rows = await destinations.json() as Array<{ id: string; personal_default: boolean }>;
      const personal = rows.find((row) => row.personal_default);
      if (!personal) throw Error('The fixture account has no personal project.');
      const source = await ownerContext.request.post(`/api/v1/projects/${personal.id}/repos`, {
        headers, data: { slug: 'starter', visibility: 'public', initialize_readme: true, description },
      });
      expect(source.status(), await source.text()).toBe(201);
      const { id } = await source.json() as { id: string };
      const ownerPage = await ownerContext.newPage();
      await ownerPage.goto(`/${owner}/starter/settings`);
      await ownerPage.getByRole('checkbox', { name: 'Share as a template' }).check();
      await ownerPage.getByRole('button', { name: 'Save template sharing' }).click();
      await expect(ownerPage.getByText('Changes saved.', { exact: true })).toBeVisible();

      const page = await visitorContext.newPage();
      await page.goto(`/${owner}/starter`);
      await page.getByRole('link', { name: 'Use template', exact: true }).click();
      await expect(page.getByRole('link', { name: `${owner}/starter` })).toBeVisible();
      await page.getByRole('textbox', { name: /^Repository name/ }).fill('starter copy');
      await page.getByRole('combobox', { name: 'Repository visibility' }).selectOption('private');
      const result = page.waitForResponse((r) => r.request().method() === 'POST' && /\/projects\/[^/]+\/repos$/.test(r.url()));
      await page.getByRole('button', { name: 'Create repository', exact: true }).click();
      const response = await result;
      expect(response.status(), await response.text()).toBe(201);
      const dest = await response.json() as { id: string; owner: string; visibility: string };
      expect(dest.owner).toBe(visitor);
      expect(dest.visibility).toBe('private');
      expect(dest.id).not.toBe(id);
      await expect(page).toHaveURL(new RegExp(`/${visitor}/starter-copy$`));
      const raw = await visitorContext.request.get(`/api/v1/repos/${dest.id}/raw?path=README.md`);
      expect(raw.status(), await raw.text()).toBe(200);
      expect(await raw.text()).toBe(`# starter\n\n${description}\n`);
      const history = await visitorContext.request.get(`/api/v1/repos/${dest.id}/history`);
      expect(history.ok(), await history.text()).toBe(true);
      const entries = await history.json() as { entries: Array<{ summary: string }> };
      expect(entries.entries.map((item) => item.summary)).toEqual(['Initialize repository']);
      const denied = await ownerContext.request.get(`/api/v1/repos/${dest.id}/raw?path=README.md`);
      expect(denied.status()).toBe(404);
      await ownerPage.getByRole('checkbox', { name: 'Share as a template' }).uncheck();
      await ownerPage.getByRole('button', { name: 'Save template sharing' }).click();
      await expect(ownerPage.getByText('Changes saved.', { exact: true })).toBeVisible();
      const revoked = await visitorContext.request.get(`/api/v1/repos/${id}/template`);
      expect(revoked.status()).toBe(404);
    } finally {
      await Promise.all([ownerContext.close(), visitorContext.close()]);
    }
  });
}
