import { expect, type Page, test } from './fixture';

const repositoryId = '10000000-0000-4000-8000-000000000001';
const issueId = '10000000-0000-4000-8000-000000000002';
const ownerId = '10000000-0000-4000-8000-000000000003';
const labelId = '10000000-0000-4000-8000-000000000004';
const milestoneId = '10000000-0000-4000-8000-000000000005';
const projectId = '10000000-0000-4000-8000-000000000006';
const timestamp = '2026-12-07T12:00:00Z';
const repositoryPath = '/river/aurora';
const api = `**/api/v1/repos/${repositoryId}`;
const owner = { id: ownerId, username: 'river', email: 'river@example.test' };
const label = {
  id: labelId, name: 'Bug', color: '#db687b', description: '',
  repository_id: repositoryId, created_at: timestamp,
};
const milestone = {
  id: milestoneId, repository_id: repositoryId, title: 'Aurora 1.0',
  state: 'open', description: '', due_date: null, created_at: timestamp, closed_at: null,
};
const baseIssue = {
  id: issueId, number: 1, repository_id: repositoryId, title: 'Track navigation',
  body: '**First step**', state: 'open', author_id: ownerId, author_username: owner.username,
  created_at: timestamp, updated_at: timestamp, assignees: [owner], labels: [label], milestone,
};

async function mockIssueApi(page: Page, canWrite: boolean, readOnly = false) {
  const payloads: unknown[] = [];
  await page.route('**/api/v1/instance', (route) => route.fulfill({
    json: { name: 'SourceLab', read_only: readOnly, allow_public_registration: true, default_repository_visibility: 'private' },
  }));
  await page.route('**/api/v1/auth/me', (route) => route.fulfill({ json: { user: owner } }));
  await page.route('**/api/v1/repos/by-path/river/aurora', (route) => route.fulfill({
    json: {
      id: repositoryId, project_id: projectId, owner: owner.username, slug: 'aurora', description: '',
      visibility: 'public', archived: false, issues_enabled: true, pulls_enabled: true,
      provisioning_state: 'active', lore_remote_name: 'aurora', lore_remote_url: null, created_at: timestamp,
    },
  }));
  await page.route(`${api}/permissions`, (route) => route.fulfill({
    json: { can_view: true, can_create_issue: true, can_comment_on_issue: true, can_write: canWrite, can_admin: canWrite, archived: false, issues_enabled: true, pulls_enabled: true },
  }));
  await page.route(`**/api/v1/issues/${issueId}/comments?*`, (route) => route.fulfill({
    json: { items: [], total: 0, page: 1, per_page: 20, total_pages: 0 },
  }));
  await page.route(`${api}/labels`, (route) => route.fulfill({ json: [label] }));
  await page.route(`${api}/milestones`, (route) => route.fulfill({ json: [milestone] }));
  await page.route(`${api}/issues?*`, (route) => route.fulfill({
    json: { items: [], total: 0, page: 1, per_page: 20, total_pages: 0 },
  }));
  await page.route(`${api}/issues`, (route) => {
    if (route.request().method() === 'POST') {
      payloads.push(route.request().postDataJSON());
      if (payloads.length === 1) return route.fulfill({ status: 503, json: { error: 'Try again shortly' } });
      return route.fulfill({ status: 201, json: baseIssue });
    }
    return route.fulfill({ json: { items: [], total: 0, page: 1, per_page: 20, total_pages: 0 } });
  });
  await page.route(`${api}/issues/${issueId}`, (route) => route.fulfill({ json: baseIssue }));
  await page.route(`${api}/issues/${issueId}/comments*`, (route) => route.fulfill({
    json: { items: [], total: 0, page: 1, per_page: 20, total_pages: 0 },
  }));
  return payloads;
}

for (const width of [1440, 390]) {
  test(`read-only mode keeps existing repository issues and board cards browsable at ${width}px without write controls`, async ({ page }) => {
    await page.setViewportSize({ width, height: 850 });
    await mockIssueApi(page, true, true);
    await page.route(`${api}/issues?*`, (route) => route.fulfill({ json: {
      items: [baseIssue], total: 1, page: 1, per_page: 20, total_pages: 1,
    } }));
    await page.route(`${api}/issue-board`, (route) => route.fulfill({ json: {
      revision: 1, enabled: true, archived: false, can_edit: true, limit: 100,
      cards: [{ issue_id: issueId, title: baseIssue.title, state: 'open', lane: 'todo', position: 1 }],
    } }));
    const writes: string[] = [];
    page.on('request', (request) => {
      const path = new URL(request.url()).pathname;
      if (path.startsWith('/api/v1/') && !['GET', 'HEAD', 'OPTIONS'].includes(request.method())) {
        writes.push(`${request.method()} ${path}`);
      }
    });

    let releaseInstance = () => {};
    const instancePolicy = new Promise<void>((resolve) => { releaseInstance = resolve; });
    await page.route('**/api/v1/instance', async (route) => {
      await instancePolicy;
      await route.fallback();
    });
    try {
      await page.goto(`${repositoryPath}/issues`);
      await expect(page.getByRole('link', { name: baseIssue.title, exact: true })).toBeVisible();
      await expect(page.getByText(/^#1 opened /)).toBeVisible();
      await expect(page.getByRole('link', { name: 'New issue', exact: true })).toHaveCount(0);
    } finally {
      releaseInstance();
    }
    await expect(page.getByText('Read-only mode.', { exact: true })).toBeVisible();
    await expect(page.getByRole('searchbox', { name: 'Search issues' })).toBeVisible();
    await expect(page.getByRole('link', { name: 'New issue', exact: true })).toHaveCount(0);
    await page.getByRole('link', { name: baseIssue.title, exact: true }).click();
    await expect(page.getByRole('heading', { name: baseIssue.title })).toBeVisible();
    await expect(page.locator('#issue-number')).toHaveText('#1');
    await expect(page.locator('h1')).toContainText(`${baseIssue.title} #1`);
    await expect(page).toHaveURL(new RegExp(`/issues/${issueId}$`));
    await expect(page.getByText('First step', { exact: true })).toBeVisible();
    await expect(page.getByRole('complementary', { name: 'Issue metadata' }).getByText('Aurora 1.0 open', { exact: true })).toBeVisible();
    await expect(page.getByRole('link', { name: 'New issue', exact: true })).toHaveCount(0);
    await expect(page.getByRole('textbox', { name: 'Add a comment' })).toHaveCount(0);
    await expect(page.getByRole('button', { name: 'Close issue' })).toHaveCount(0);
    await expect(page.getByRole('button', { name: 'Add to to-do list' })).toHaveCount(0);
    await expect(page.getByRole('searchbox', { name: 'Search users to assign' })).toHaveCount(0);
    await expect(page.getByRole('checkbox', { name: 'Bug' })).toHaveCount(0);
    await expect(page.getByRole('combobox', { name: 'Change milestone' })).toHaveCount(0);

    await page.goto(`${repositoryPath}/issues/new`);
    await expect(page.getByText('This instance is read-only. New issues cannot be created.')).toBeVisible();
    await expect(page.getByRole('textbox', { name: 'Title' })).toHaveCount(0);
    await expect(page.getByRole('button', { name: 'Create issue' })).toHaveCount(0);

    await page.goto(`${repositoryPath}/issues/board`);
    await expect(page.getByText('This instance is read-only. You can still view the board.')).toBeVisible();
    await expect(page.getByRole('searchbox', { name: 'Find an issue' })).toHaveCount(0);
    await expect(page.getByRole('combobox', { name: /Move .* to column/ })).toHaveCount(0);
    await page.getByRole('link', { name: baseIssue.title, exact: true }).click();
    await expect(page.getByRole('heading', { name: baseIssue.title })).toBeVisible();
    expect(writes).toEqual([]);
  });
}

test('production surface opens a responsive issue modal with Markdown and metadata', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  const payloads = await mockIssueApi(page, true);
  await page.goto(`${repositoryPath}/issues`);
  const trigger = page.getByRole('link', { name: 'New issue' });
  await trigger.click();
  const dialog = page.getByRole('dialog', { name: 'New issue' });
  await expect(dialog).toBeVisible();
  await expect(dialog.getByRole('button', { name: 'Create issue' })).toBeInViewport();
  await expect(page).toHaveURL(/\/river\/aurora\/issues$/);
  const title = dialog.getByRole('textbox', { name: 'Title' });
  await expect(title).toBeFocused();
  await title.fill('Track navigation');
  const description = dialog.getByRole('textbox', { name: 'Description' });
  await description.fill('First step');
  await description.selectText();
  await dialog.getByRole('button', { name: 'Bold', exact: true }).click();
  await expect(description).toHaveValue('**First step**');
  const markdown = '**First *step*** with <mark>literal tags</mark>.';
  await description.fill(markdown);
  await dialog.getByRole('checkbox', { name: 'Bug' }).check();
  await dialog.getByRole('button', { name: 'Assign yourself' }).click();
  await dialog.getByRole('combobox', { name: 'Milestone' }).selectOption(milestoneId);
  await dialog.getByRole('button', { name: 'Preview', exact: true }).click();
  const preview = dialog.getByRole('region', { name: 'Description preview' });
  await expect(preview.locator('strong em')).toHaveText('step');
  await expect(preview).toContainText('<mark>literal tags</mark>');
  await expect(preview.locator('mark')).toHaveCount(0);
  expect(await dialog.evaluate((element) => element.scrollWidth <= element.clientWidth)).toBe(true);
  await page.keyboard.press('Escape');
  await expect(dialog).toBeHidden();
  await expect(trigger).toBeFocused();
  await trigger.click();
  await expect(title).toHaveValue('Track navigation');
  await expect(dialog.getByRole('checkbox', { name: 'Bug' })).toBeChecked();
  await dialog.getByRole('button', { name: 'Create issue' }).click();
  await expect(dialog.getByRole('alert')).toHaveText('Try again shortly');
  await expect(dialog.getByRole('button', { name: 'Create issue' })).toBeEnabled();
  await dialog.getByRole('button', { name: 'Create issue' }).click();
  await expect(page).toHaveURL(new RegExp(`/issues/${issueId}$`));
  expect(payloads).toEqual(Array.from({ length: 2 }, () => ({
    title: 'Track navigation', body: markdown, label_ids: [labelId],
    assignee_ids: [ownerId], milestone_id: milestoneId,
  })));
});

test.describe('Issue comments on touch screens', () => {
  test.use({ hasTouch: true, viewport: { width: 390, height: 844 } });

  test('previews and posts a formatted comment from the shared editor', async ({ page }) => {
    await mockIssueApi(page, true);
    await page.route(`**/api/v1/issues/${issueId}/comments`, (route) => {
      expect(route.request().method()).toBe('POST');
      expect(route.request().postDataJSON()).toEqual({ body: '**Touch review**' });
      return route.fulfill({ status: 201, json: {
        id: '10000000-0000-4000-8000-000000000007', issue_id: issueId,
        body: '**Touch review**', created_at: timestamp,
      } });
    });
    await page.goto(`${repositoryPath}/issues/${issueId}`);
    const comments = page.getByRole('region', { name: /Comments/ });
    const field = comments.getByRole('textbox', { name: 'Add a comment' });
    await field.fill('Touch review');
    await field.selectText();
    await comments.getByRole('button', { name: 'Bold' }).tap();
    await expect(field).toHaveValue('**Touch review**');
    const toggle = comments.getByRole('button', { name: 'Preview' });
    await toggle.tap();
    await expect(comments.locator('strong')).toHaveText('Touch review');
    await comments.getByRole('button', { name: 'Comment', exact: true }).tap();
    await expect(toggle).toHaveAttribute('aria-pressed', 'false');
    await expect(field).toHaveValue('');
    await expect(comments.getByRole('listitem').locator('strong')).toHaveText('Touch review');
  });
});

test('production surface preserves the direct issue form without restricted metadata controls', async ({ page }) => {
  await mockIssueApi(page, false);
  await page.goto(`${repositoryPath}/issues/new`);
  await expect(page.getByRole('heading', { name: 'New issue' })).toBeVisible();
  await expect(page.getByRole('textbox', { name: 'Description' })).toBeVisible();
  await expect(page.getByRole('checkbox', { name: 'Bug' })).toHaveCount(0);
  await expect(page.getByRole('combobox', { name: 'Milestone' })).toHaveCount(0);
  await expect(page.getByRole('button', { name: 'Assign yourself' })).toHaveCount(0);
});

test('production surface dismisses the issue modal only on a complete backdrop click', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 900 });
  await mockIssueApi(page, true);
  let finishSubmission = () => {};
  const submitting = new Promise<void>((resolve) => { finishSubmission = resolve; });
  await page.route(`${api}/issues`, async (route) => {
    if (route.request().method() !== 'POST') return route.fallback();
    await submitting;
    return route.fulfill({ status: 503, json: { error: 'Try again shortly' } });
  });

  await page.goto(`${repositoryPath}/issues`);
  const trigger = page.getByRole('link', { name: 'New issue' });
  await trigger.click();
  const dialog = page.getByRole('dialog', { name: 'New issue' });
  const title = dialog.getByRole('textbox', { name: 'Title' });
  await title.fill('Keep this draft');

  // The dialog itself receives both backdrop events and its own padding clicks.
  const bounds = await dialog.boundingBox();
  if (!bounds) throw new Error('Issue dialog was not laid out');
  const inside = { x: bounds.x + 10, y: bounds.y + 10 };
  await page.mouse.click(inside.x, inside.y);
  await expect(dialog).toBeVisible();

  await page.mouse.move(inside.x, inside.y);
  await page.mouse.down();
  await page.mouse.move(1, 1);
  await page.mouse.up();
  await expect(dialog).toBeVisible();

  await page.mouse.click(1, 1);
  await expect(dialog).toBeHidden();
  await expect(trigger).toBeFocused();
  await trigger.click();
  await expect(title).toHaveValue('Keep this draft');

  try {
    await dialog.getByRole('button', { name: 'Create issue' }).click();
    await expect(dialog.getByRole('button', { name: 'Close new issue' })).toBeDisabled();
    await page.mouse.click(1, 1);
    await expect(dialog).toBeVisible();
  } finally {
    finishSubmission();
  }
  await expect(dialog.getByRole('alert')).toHaveText('Try again shortly');
  await page.mouse.click(1, 1);
  await expect(dialog).toBeHidden();
});

test.describe('touch dismissal', () => {
  test.use({ hasTouch: true, viewport: { width: 390, height: 844 } });

  test('production surface dismisses the issue modal on a mobile backdrop tap without requestClose', async ({ page }) => {
    await page.addInitScript(() => {
      // Exercise older browsers' cancel/close fallback.
      Reflect.deleteProperty(HTMLDialogElement.prototype, 'requestClose');
    });
    await mockIssueApi(page, true);
    await page.goto(`${repositoryPath}/issues`);
    await page.getByRole('link', { name: 'New issue' }).tap();
    const dialog = page.getByRole('dialog', { name: 'New issue' });
    await expect(dialog).toBeVisible();
    await dialog.getByRole('textbox', { name: 'Title' }).tap();
    await expect(dialog).toBeVisible();
    await page.touchscreen.tap(1, 1);
    await expect(dialog).toBeHidden();
  });
});

test('production surface keeps the selected issue when an earlier detail response arrives late', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await page.emulateMedia({ colorScheme: 'dark' });
  await mockIssueApi(page, true);
  const secondId = '10000000-0000-4000-8000-000000000007';
  const second = { ...baseIssue, id: secondId, number: 2, title: 'Second issue' };
  const firstPath = `${repositoryPath}/issues/${issueId}`;
  const secondPath = `${repositoryPath}/issues/${secondId}`;
  let releaseFirst!: () => void;
  const holdFirst = new Promise<void>((resolve) => { releaseFirst = resolve; });
  await page.route(`${api}/issues/${issueId}`, async (route) => {
    await holdFirst;
    await route.fulfill({ json: baseIssue });
  });
  await page.route(`${api}/issues/${secondId}`, (route) => route.fulfill({ json: second }));
  await page.route('**/api/v1/issues/*/comments?*', (route) => route.fulfill({
    json: { items: [], total: 0, page: 1, per_page: 100, total_pages: 0 },
  }));
  try {
    const firstRequest = page.waitForRequest((request) => request.url().endsWith(`/api/v1/repos/${repositoryId}/issues/${issueId}`));
    await page.goto(firstPath);
    await firstRequest;
    // Exercise a normal client-side link to another issue without unloading the app.
    await page.evaluate((href) => {
      const link = document.createElement('a');
      link.href = href;
      link.textContent = 'Navigate to second issue';
      document.querySelector('main')?.prepend(link);
    }, secondPath);
    await page.getByRole('link', { name: 'Navigate to second issue' }).click();
    await expect(page).toHaveURL(new RegExp(`${secondPath}$`));
    await expect(page.getByRole('heading', { name: second.title, exact: true })).toBeVisible();
    const firstResponse = page.waitForResponse((response) => response.url().endsWith(`/api/v1/repos/${repositoryId}/issues/${issueId}`));
    releaseFirst();
    await (await firstResponse).finished();
    await page.evaluate(() => new Promise<void>((resolve) => requestAnimationFrame(() => requestAnimationFrame(() => resolve()))));
    await expect(page.getByRole('heading', { name: second.title, exact: true })).toBeVisible({ timeout: 1000 });
    await expect(page.getByRole('heading', { name: baseIssue.title, exact: true })).toHaveCount(0);
  } finally {
    releaseFirst();
  }
});

for (const width of [390, 1440]) {
  test(`uses a pinned native issue template without replacing a draft at ${width}px`, async ({ page }, info) => {
    test.skip(info.project.name !== 'preview', 'The browser test intercepts API responses.');
    await page.setViewportSize({ width, height: 850 });
    await page.emulateMedia({ colorScheme: width === 390 ? 'dark' : 'light' });
    const payloads = await mockIssueApi(page, false);
    const pin = 'a'.repeat(64);
    const source = '## Repro steps\n\n- \n\n## Expected behaviour';
    await page.route(`${api}/branch-catalog`, (route) => route.fulfill({
      json: { default_id: 'native-default', can_publish: false, branches: [
        { id: 'other', name: 'elsewhere', category: '', current: true, revision: 'b'.repeat(64) },
        { id: 'native-default', name: 'main', category: '', current: false, revision: pin },
      ] },
    }));
    await page.route(`${api}/file?*`, (route) => {
      const params = new URL(route.request().url()).searchParams;
      expect(params.get('path')).toBe('ISSUE_TEMPLATE.md');
      expect(params.get('revision')).toBe(pin);
      return route.fulfill({ json: { path: 'ISSUE_TEMPLATE.md', revision: pin, content: source, is_binary: false } });
    });
    const modal = width === 390;
    await page.goto(`${repositoryPath}/issues${modal ? '' : '/new'}`);
    if (modal) await page.getByRole('link', { name: 'New issue' }).click();
    const composer = modal ? page.getByRole('dialog', { name: 'New issue' }) : page.getByRole('region', { name: 'Issue composer' });
    const description = composer.getByRole('textbox', { name: 'Description' });
    const action = composer.getByRole('button', { name: 'Use issue template' });
    await expect(action).toBeEnabled();
    await expect(description).toHaveValue('');
    await description.fill('My existing draft');
    await expect(action).toBeDisabled();
    await expect(description).toHaveValue('My existing draft');
    await description.fill('');
    await action.click();
    await expect(description).toHaveValue(source);
    await composer.getByRole('textbox', { name: 'Title' }).fill('Template test');
    await composer.getByRole('button', { name: 'Create issue' }).click();
    await expect(composer.getByRole('alert')).toHaveText('Try again shortly');
    await expect(description).toHaveValue(source);
    expect(payloads).toEqual([{ title: 'Template test', body: source }]);
  });
}

for (const [width, colorScheme] of [[320, 'dark'], [390, 'light'], [1440, 'dark']] as const) {
  test(`issue deletion requires confirmation and supports a keyboard retry at ${width}px`, async ({ page }, info) => {
    test.skip(info.project.name !== 'preview', 'Exercises the compiled dialog with controlled server responses.');
    await page.setViewportSize({ width, height: 840 });
    await page.emulateMedia({ colorScheme });
    await mockIssueApi(page, false);
    const pending = Promise.withResolvers<void>();
    let deleteRequests = 0;
    await page.route(`${api}/issues/${issueId}`, async (route) => {
      if (route.request().method() === 'GET') {
        await route.fulfill({ json: { ...baseIssue, can_close: true, can_delete: true } });
      } else {
        expect(route.request().method()).toBe('DELETE');
        if (++deleteRequests === 1) {
          await pending.promise;
          await route.fulfill({ status: 503, json: { error: 'Could not delete the issue. Try again.' } });
        } else {
          await route.fulfill({ status: 204 });
        }
      }
    });
    await page.goto(`${repositoryPath}/issues/${issueId}`);
    const trigger = page.getByRole('button', { name: 'Delete issue', exact: true });
    const dialog = page.getByRole('dialog', { name: 'Delete issue?' });
    const cancel = dialog.getByRole('button', { name: 'Cancel' });
    await expect(page.getByRole('button', { name: 'Close issue', exact: true })).toBeVisible();
    await trigger.press('Enter');
    await expect(cancel).toBeFocused();
    await cancel.press('Enter');
    await expect(dialog).toBeHidden();
    await expect(trigger).toBeFocused();
    expect(deleteRequests).toBe(0);

    await trigger.press('Enter');
    const confirm = dialog.getByRole('button', { name: 'Delete issue', exact: true });
    try {
      await confirm.press('Enter');
      await expect.poll(() => deleteRequests).toBe(1);
      const deleting = dialog.getByRole('button', { name: 'Deleting…' });
      await expect(deleting).toBeFocused();
      await expect(deleting).toHaveAttribute('aria-disabled', 'true');
      await page.keyboard.press('Enter');
    } finally {
      pending.resolve();
    }
    await expect(dialog.getByRole('alert')).toContainText('Try again.');
    await expect(confirm).toBeFocused();
    expect(deleteRequests).toBe(1);
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
    await page.keyboard.press('Enter');
    await expect(page).toHaveURL(`${repositoryPath}/issues`);
    await expect(dialog).toBeHidden();
    expect(deleteRequests).toBe(2);
  });
}

test('issue actions follow the server capabilities and stay unavailable in read-only mode', async ({ page }, info) => {
  test.skip(info.project.name !== 'preview', 'Uses fixture capabilities.');
  for (const readOnly of [false, true]) {
    await mockIssueApi(page, true, readOnly);
    await page.route(`${api}/issues/${issueId}`, (route) => route.fulfill({
      json: { ...baseIssue, can_close: readOnly, can_delete: readOnly },
    }));
    await page.goto(`${repositoryPath}/issues/${issueId}`);
    await expect(page.getByRole('heading', { name: baseIssue.title })).toBeVisible();
    await expect(page.getByRole('button', { name: 'Close issue', exact: true })).toHaveCount(0);
    await expect(page.getByRole('button', { name: 'Delete issue', exact: true })).toHaveCount(0);
    if (!readOnly) await expect(page.getByRole('textbox', { name: 'Add a comment' })).toBeVisible();
  }
});
