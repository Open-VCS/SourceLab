import { expect, test } from './fixture';

const id = '10000000-0000-4000-8000-000000000051';
const user = { id: '10000000-0000-4000-8000-000000000053', username: 'river', email: 'river@example.test' };
const initialRevision = 'a'.repeat(64);
const newerRevision = 'b'.repeat(64);
const savedRevision = 'c'.repeat(64);
const createRevision = 'd'.repeat(64);
const remote = 'lores://forge.example.test/river/studio.wiki';

for (const width of [1440, 390]) {
  test(`production surface: repository wiki creates and refreshes a native home at ${width}px`, async ({ page, context, baseURL }) => {
    test.skip(test.info().project.name === 'api', 'Browser fixture test');
    if (!baseURL) throw Error('Preview URL is required');
    await page.setViewportSize({ width, height: 850 });
    await page.emulateMedia({ colorScheme: width === 390 ? 'dark' : 'light' });
    await context.addCookies([{ name: 'sourcelab_csrf', value: 'wiki-test', url: baseURL }]);
    await page.route('**/api/v1/auth/me', (route) => route.fulfill({ json: { user } }));
    await page.route('**/api/v1/instance', (route) => route.fulfill({ json: { name: 'SourceLab', allow_public_registration: true, default_repository_visibility: 'private' } }));
    await page.route('**/api/v1/repos/by-path/river/studio', (route) => route.fulfill({ json: {
      id, project_id: '10000000-0000-4000-8000-000000000050', owner: 'river', slug: 'studio', description: '',
      visibility: 'private', archived: false, issues_enabled: true, pulls_enabled: true, provisioning_state: 'active',
      lore_remote_name: 'river/studio', lore_remote_url: 'lores://forge.example.test/river/studio', created_at: '2026-12-01T00:00:00Z',
    } }));
    await page.route(`**/api/v1/repos/${id}/permissions`, (route) => route.fulfill({ json: {
      can_view: true, can_write: true, can_admin: true, can_create_issue: true, archived: false, issues_enabled: true, pulls_enabled: true,
    } }));
    await page.route(`**/api/v1/repos/${id}/open-counts`, (route) => route.fulfill({ json: { open_issues: 0, open_pull_requests: 0 } }));
    let markdown = '';
    let guide = '# Native setup guide\n\n[Return to handbook](../Home.md)';
    const guidePath = 'Guides/Set up.md';
    const newPath = 'Guides/Build/Windows.md';
    let additional = '';
    let revision = initialRevision;
    let edits = 0;
    let enabled = true;
    let historyReads = 0;
    let revisionChecks = 0;
    let pageReads = 0;
    await page.route((url) => url.pathname === `/api/v1/repos/${id}/wiki`, (route) => {
      const params = new URL(route.request().url()).searchParams;
      const selected = params.get('page') ?? 'Home.md';
      if (route.request().method() === 'POST') {
        expect(route.request().headers()['x-csrf-token']).toBe('wiki-test');
        expect(route.request().postDataJSON()).toEqual({ markdown: '# Studio handbook' });
        markdown = '# Studio handbook';
        return route.fulfill({ status: 201, json: { path: 'Home.md', revision, lore_url: remote } });
      }
      if (route.request().method() === 'PUT') {
        expect(route.request().headers()['x-csrf-token']).toBe('wiki-test');
        const draft = route.request().postDataJSON();
        if (draft.create_only) {
          expect(draft).toEqual({ markdown: '# Windows builds', expected_revision: savedRevision, create_only: true });
          if (selected === guidePath) return route.fulfill({ status: 409, json: { error: 'That wiki path is already used.' } });
          expect(selected).toBe(newPath);
          additional = draft.markdown;
          revision = createRevision;
          return route.fulfill({ status: 201, json: { revision } });
        }
        if (selected === guidePath) {
          expect(draft).toEqual({ markdown: '# Updated setup guide', expected_revision: savedRevision });
          guide = draft.markdown;
          return route.fulfill({ json: { revision } });
        }
        edits += 1;
        expect(draft).toEqual({ markdown: '# Draft from browser', expected_revision: edits === 1 ? initialRevision : newerRevision });
        if (draft.expected_revision !== revision) return route.fulfill({status:409,json:{error:'The wiki changed; refresh it before applying your draft.'}});
        markdown = draft.markdown;
        revision = savedRevision;
        return route.fulfill({ json: { revision } });
      }
      if (params.get('history') === '1') {
        expect(selected).toBe('Home.md');
        historyReads += 1;
        if (historyReads === 1) return route.fulfill({ status: 503, json: { error: 'Busy' } });
        return route.fulfill({ json: { revision, history: {
          entries: [{ revision, summary: 'Add handbook', committed_at: '2026-12-12T00:00:00Z' }],
          examined: 16, complete: false,
        } } });
      }
      if (route.request().method() === 'PATCH') {
        expect(route.request().headers()['x-csrf-token']).toBe('wiki-test');
        enabled = route.request().postDataJSON().enabled;
        return route.fulfill({ status: 204 });
      }
      if (params.get('revision_only') === '1') {
        revisionChecks++;
        return route.fulfill({ json: { state: enabled ? 'active' : 'disabled', revision,
          can_manage: true, can_edit: enabled, lore_url: remote } });
      }
      pageReads++;
      return route.fulfill({ json: {
        state: markdown ? enabled ? 'active' : 'disabled' : 'not_created', can_create: !markdown, can_manage: !!markdown, can_edit: !!markdown && enabled,
        path: selected, pages: enabled && markdown ? (additional ? [guidePath, newPath] : [guidePath]) : [],
        markdown: enabled ? (selected === guidePath ? guide : selected === newPath ? additional : markdown) : '', revision: enabled && markdown ? revision : '', lore_url: enabled && markdown ? remote : '',
      } });
    });

    await page.goto('/river/studio/wiki');
    await expect(page.getByRole('heading', { name: 'Wiki', exact: true })).toBeVisible();
    await expect(page.getByRole('searchbox', { name: 'Filter wiki pages' })).toHaveCount(0);
    if (width === 1440) await expect(page.getByRole('link', { name: 'Wiki', exact: true })).toHaveAttribute('aria-current', 'page');
    await page.getByLabel('Home page Markdown', { exact: true }).fill('# Studio handbook');
    await page.getByRole('button', { name: 'Preview', exact: true }).click();
    await expect(page.getByRole('heading', { name: 'Studio handbook', exact: true })).toBeVisible();
    await page.getByRole('button', { name: 'Publish wiki home', exact: true }).click();
    await expect(page.getByLabel('Native clone URL')).toHaveValue(remote);
    const filter = page.getByRole('searchbox', { name: 'Filter wiki pages' });
    const indexedPages = page.getByRole('navigation', { name: 'Wiki pages' });
    await filter.fill('guides  SET');
    await expect(indexedPages.getByRole('link', { name: 'Guides/Set up' })).toBeVisible();
    await expect(indexedPages.getByRole('link', { name: 'Home', exact: true })).toHaveCount(0);
    await filter.fill('not indexed');
    await expect(page.getByText('No indexed page paths match.')).toBeVisible();
    await filter.fill('');
    await expect(indexedPages.getByRole('link', { name: 'Home', exact: true })).toHaveAttribute('aria-current', 'page');
    await expect(page.getByRole('heading', { name: 'Studio handbook', exact: true })).toBeVisible();
    await expect(page.getByRole('button', { name: 'Publish wiki home', exact: true })).toHaveCount(0);
    expect(historyReads).toBe(0);
    const previousReads = pageReads;
    await page.evaluate(() => document.dispatchEvent(new Event('visibilitychange')));
    await expect.poll(() => revisionChecks).toBe(1);
    expect(pageReads).toBe(previousReads);
    const historyToggle = page.getByRole('button', { name: 'History', exact: true });
    await historyToggle.click();
    const history = page.getByRole('region', { name: 'Recent page history' });
    await expect(history.getByRole('alert')).toHaveText('Could not verify wiki history. Try again.');
    await history.getByRole('button', { name: 'Retry history' }).click();
    await expect(history.getByText('Add handbook')).toBeVisible();
    await expect(history.getByText(/16 verified revisions; older changes are not shown/)).toBeVisible();
    await historyToggle.click();
    await expect(history).toHaveCount(0);
    markdown = '# Updated in Lore\n\n[Open the setup guide](Guides/Set%20up.md#native-setup-guide)';
    await page.getByRole('button', { name: 'Refresh wiki', exact: true }).click();
    await expect(page.getByRole('heading', { name: 'Updated in Lore', exact: true })).toBeVisible();
    const crossPage = page.getByRole('link', { name: 'Open the setup guide', exact: true });
    await expect(crossPage).toHaveAttribute('href', '/river/studio/wiki?page=Guides%2FSet+up.md#native-setup-guide');
    await crossPage.click();
    await expect(page.getByRole('heading', { name: 'Native setup guide' })).toHaveAttribute('id', /-heading-native-setup-guide$/);
    await page.getByRole('link', { name: 'Return to handbook' }).click();
    await expect(page).toHaveURL(/wiki$/);
    await expect(page.getByRole('heading', { name: 'Updated in Lore', exact: true })).toBeVisible();
    await page.getByRole('button', { name: 'Edit Home', exact: true }).click();
    const draft = page.getByLabel('Home page Markdown', { exact: true });
    await draft.fill('# Draft from browser');
    revision = newerRevision;
    markdown = '# More changes from Lore';
    await page.getByRole('button', { name: 'Save changes', exact: true }).click();
    await expect(page.getByRole('alert')).toHaveText('The wiki changed; refresh it before applying your draft.');
    await expect(draft).toHaveValue('# Draft from browser');
    await expect(page.getByRole('button', { name: 'Refresh wiki', exact: true })).toBeEnabled();
    await page.evaluate(() => document.dispatchEvent(new Event('visibilitychange')));
    await expect(draft).toHaveValue('# Draft from browser');
    await expect(page.getByRole('button', { name: 'Save changes', exact: true })).toBeDisabled();
    await page.getByText('Review the latest Home page', { exact: true }).click();
    await expect(page.getByRole('heading', { name: 'More changes from Lore', exact: true })).toBeVisible();
    await page.getByRole('button', { name: 'Keep draft against this revision', exact: true }).click();
    await page.getByRole('button', { name: 'Save changes', exact: true }).click();
    await expect(page.getByRole('heading', { name: 'Draft from browser', exact: true })).toBeVisible();
    await page.getByRole('button', { name: 'Disable wiki', exact: true }).click();
    await expect(page.getByRole('heading', { name: 'Draft from browser', exact: true })).toHaveCount(0);
    await page.getByRole('button', { name: 'Enable wiki', exact: true }).click();
    await expect(page.getByRole('heading', { name: 'Draft from browser', exact: true })).toBeVisible();
    const pages = page.getByRole('navigation', { name: 'Wiki pages' });
    await pages.getByRole('link', { name: 'Guides/Set up' }).click();
    await expect(page).toHaveURL(/page=Guides%2FSet\+up.md$/);
    await expect(page.getByRole('heading', { name: 'Native setup guide' })).toBeVisible();
    const editGuide = page.getByRole('button', { name: 'Edit Guides/Set up', exact: true });
    const guideMarkdown = page.getByLabel('Guides/Set up page Markdown', { exact: true });
    await editGuide.press('Enter');
    await expect(guideMarkdown).toBeFocused();
    await guideMarkdown.fill('Unsaved edit');
    await page.getByRole('button', { name: 'Cancel editing', exact: true }).press('Enter');
    await expect(editGuide).toBeFocused();
    await expect(page.getByRole('heading', { name: 'Native setup guide' })).toBeVisible();
    await editGuide.press('Enter');
    await expect(guideMarkdown).toBeFocused();
    await guideMarkdown.fill('# Updated setup guide');
    await page.getByRole('button', { name: 'Save changes', exact: true }).click();
    await expect(page.getByRole('heading', { name: 'Updated setup guide' })).toBeVisible();
    const newPageButton = page.getByRole('button', { name: 'New page', exact: true });
    const path = page.getByLabel('Page path', { exact: true });
    await newPageButton.press('Enter');
    await expect(path).toBeFocused();
    await path.fill('Discarded page.md');
    await page.getByRole('button', { name: 'Cancel new page', exact: true }).press('Enter');
    await expect(newPageButton).toBeFocused();
    await newPageButton.press('Enter');
    await expect(path).toBeFocused();
    await expect(path).toBeEmpty();
    const createPage = page.getByRole('button', { name: 'Create page', exact: true });
    const newDraft = page.getByLabel('New page Markdown', { exact: true });
    await newDraft.fill('# Windows builds');
    await path.fill('../Escape.md');
    await expect(createPage).toBeDisabled();
    await path.fill(guidePath);
    await createPage.click();
    await expect(page.getByRole('alert')).toHaveText('That wiki path is already used.');
    await expect(newDraft).toHaveValue('# Windows builds');
    await path.fill(newPath);
    await createPage.click();
    await expect(page).toHaveURL(/page=Guides%2FBuild%2FWindows.md$/);
    await expect(page.getByRole('heading', { name: 'Windows builds' })).toBeVisible();
    await expect(pages.getByRole('link', { name: 'Guides/Build/Windows', exact: true })).toHaveAttribute('aria-current', 'page');
    await pages.getByRole('link', { name: 'Home', exact: true }).click();
    await expect(page.getByRole('heading', { name: 'Draft from browser', exact: true })).toBeVisible();
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
  });
}
