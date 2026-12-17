import { expect, test, type BrowserContext, type Locator, type Page } from './fixture';

const repository = {
  id: '00000000-0000-4000-8000-000000000051',
  project_id: '00000000-0000-4000-8000-000000000052',
  owner: 'river', slug: 'renderer', description: '', visibility: 'private',
  archived: false, issues_enabled: true, pulls_enabled: true, provisioning_state: 'active',
  lore_remote_name: 'river/renderer', lore_remote_url: null, created_at: '2026-12-01T00:00:00Z',
};
const owner = { id: '00000000-0000-4000-8000-000000000053', username: repository.owner, email: 'river@example.test' };
const label = {
  id: '00000000-0000-4000-8000-000000000054', repository_id: repository.id,
  name: 'Needs review', description: '', color: '#1f6feb', created_at: repository.created_at,
};

async function mockRepositoryLabelsPage(page: Page, context: BrowserContext, baseURL: string | undefined) {
  if (!baseURL) throw Error('Preview URL is required');
  await context.addCookies([{ name: 'sourcelab_csrf', value: 'label-fixture', url: baseURL }]);

  const path = `/${repository.owner}/${repository.slug}`;
  const resource = `**/api/v1/repos/${repository.id}`;
  await page.route('**/api/v1/auth/me', (route) => route.fulfill({ json: { user: owner } }));
  await page.route(`**/api/v1/repos/by-path${path}`, (route) => route.fulfill({ json: repository }));
  await page.route(`${resource}/permissions`, (route) => route.fulfill({ json: {
    can_view: true, can_write: true, can_admin: true, can_create_issue: true,
    archived: false, issues_enabled: true, pulls_enabled: true,
  } }));
  await page.route(`${resource}/settings?include_storage=false`, (route) => route.fulfill({ json: {
    repository, owner, collaborators: [], default_branch_supported: false,
    storage: { storage_bytes: 0, revision_count: 0, latest_revision: '', stats_available: false },
  } }));
  return { path, resource };
}

function editButtonFor(region: Locator, name: string) {
  return region.getByRole('row', { name: new RegExp(name) }).getByRole('button', { name: 'Edit', exact: true });
}

for (const [width, colorScheme] of [[320, 'dark'], [1440, 'light']] as const) {
  test(`repository label deletion requires confirmation and preserves the row on failure at ${width}px`, async ({ page, context, baseURL }) => {
    await page.setViewportSize({ width, height: 900 });
    await page.emulateMedia({ colorScheme });
    const { path, resource } = await mockRepositoryLabelsPage(page, context, baseURL);
    let deleted = false;
    let attempts = 0;
    let holdDelete = false;
    const firstDelete = Promise.withResolvers<void>();
    await page.route(`${resource}/labels`, (route) => route.fulfill({ json: deleted ? [] : [label] }));
    await page.route(`${resource}/labels/${label.id}`, async (route) => {
      expect(route.request().method()).toBe('DELETE');
      expect(route.request().headers()['x-csrf-token']).toBe('label-fixture');
      if (++attempts === 1) {
        if (holdDelete) await firstDelete.promise;
        return route.fulfill({ status: 503, json: { error: 'Service unavailable. Try again.' } });
      }
      deleted = true;
      return route.fulfill({ status: 204 });
    });

    await page.goto(`${path}/settings/labels`);
    const region = page.getByRole('region', { name: 'Repository labels' });
    const row = region.getByRole('row', { name: /Needs review/ });
    const trigger = row.getByRole('button', { name: 'Delete', exact: true });
    const dialog = page.getByRole('dialog', { name: 'Delete label' });
    const cancel = dialog.getByRole('button', { name: 'Cancel' });
    const confirm = dialog.getByRole('button', { name: 'Delete label' });

    for (const dismissal of ['cancel', 'escape', 'backdrop']) {
      await trigger.click();
      await expect(cancel).toBeFocused();
      expect(attempts).toBe(0);
      await expect(dialog).toHaveAccessibleDescription(/Needs review.*all issues/);
      if (dismissal === 'cancel') await cancel.click();
      else if (dismissal === 'escape') await page.keyboard.press('Escape');
      else await page.mouse.click(3, 3);
      await expect(dialog).toBeHidden();
      await expect(trigger).toBeFocused();
      expect(attempts).toBe(0);
    }

    await trigger.click();
    holdDelete = true;
    await confirm.click();
    try {
      await expect(dialog.getByRole('button', { name: 'Deleting…' })).toBeDisabled();
      await page.keyboard.press('Escape');
      await page.mouse.click(3, 3);
      await expect(dialog).toBeVisible();
      expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
    } finally {
      firstDelete.resolve();
    }
    await expect(dialog.getByRole('alert')).toHaveText('Service unavailable. Try again.');
    await expect(cancel).toBeFocused();
    await expect(confirm).toBeEnabled();
    await confirm.click();
    await expect(dialog).toBeHidden();
    await expect(region.getByRole('status')).toHaveText('Deleted label Needs review.');
    await expect(region.getByRole('textbox', { name: 'Name', exact: true })).toBeFocused();
    await expect(row).toHaveCount(0);
    expect(attempts).toBe(2);
    await page.reload();
    await expect(region.getByText('No labels yet.')).toBeVisible();
  });

  test(`repository label editing moves focus to the form and back to its row at ${width}px`, async ({ page, context, baseURL }) => {
    await page.setViewportSize({ width, height: 700 });
    await page.emulateMedia({ colorScheme });
    const { path, resource } = await mockRepositoryLabelsPage(page, context, baseURL);
    const startingName = 'Z needs review';
    const fillers = Array.from({ length: 24 }, (_, i) => ({
      ...label,
      name: `Label ${i + 1}`,
      id: `00000000-0000-4000-8000-${String(i + 100).padStart(12, '0')}`,
    }));
    let currentLabel = { ...label, name: startingName };
    let attempts = 0;
    const delayedSave = Promise.withResolvers<void>();
    await page.route(`${resource}/labels`, (route) => route.fulfill({ json: [...fillers, currentLabel] }));
    await page.route(`${resource}/labels/${label.id}`, async (route) => {
      expect(route.request().method()).toBe('PATCH');
      expect(route.request().headers()['x-csrf-token']).toBe('label-fixture');
      attempts++;
      if (attempts === 1) return route.fulfill({ status: 503, json: { error: 'Save failed. Try again.' } });
      if (attempts === 3) await delayedSave.promise;
      currentLabel = { ...currentLabel, ...route.request().postDataJSON() };
      return route.fulfill({ json: currentLabel });
    });

    await page.goto(`${path}/settings/labels`);
    const region = page.getByRole('region', { name: 'Repository labels' });
    const edit = region.getByRole('form', { name: 'Edit label' });
    const editName = edit.getByRole('textbox', { name: 'Name', exact: true });
    const createName = region.getByRole('textbox', { name: 'Name', exact: true }).first();
    const save = edit.getByRole('button', { name: 'Save', exact: true });
    const trigger = editButtonFor(region, startingName);
    await trigger.scrollIntoViewIfNeeded();
    await expect(trigger).toBeInViewport();
    if (width === 320) await trigger.click();
    else await trigger.press('Enter');
    await expect(editName).toBeFocused();
    await expect(editName).toBeInViewport();
    await expect(editName).toHaveValue(startingName);
    await edit.getByRole('button', { name: 'Cancel', exact: true }).click();
    await expect(edit).toHaveCount(0);
    await expect(trigger).toBeFocused();
    await expect(trigger).toBeInViewport();
    expect(attempts).toBe(0);

    await trigger.press('Enter');
    const renamed = 'A renamed label';
    await editName.fill(renamed);
    await editName.press('Enter');
    await expect(region.getByRole('alert')).toHaveText('Save failed. Try again.');
    await expect(editName).toHaveValue(renamed);
    await save.click();
    await expect(edit).toHaveCount(0);
    const renamedTrigger = editButtonFor(region, renamed);
    await expect(renamedTrigger).toBeFocused();
    await expect(renamedTrigger).toBeInViewport();

    await renamedTrigger.press('Enter');
    await editName.fill('Second rename');
    await editName.press('Enter');
    try {
      await expect(save).toBeDisabled();
      await createName.focus();
    } finally {
      delayedSave.resolve();
    }
    await expect(edit).toHaveCount(0);
    await expect(createName).toBeFocused();
    await expect(editButtonFor(region, 'Second rename')).toBeVisible();
    expect(attempts).toBe(3);
  });
}
