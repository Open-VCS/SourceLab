import { expect, test } from '@playwright/test';

const repoId = '00000000-0000-4000-8000-000000000040';
const ownerId = '00000000-0000-4000-8000-000000000042';
const repoPath = '/river/renderer';
const firstRevision = '1'.repeat(64);
const secondRevision = '2'.repeat(64);
type Snapshot = {
  revision: string;
  properties: { name: string; value: string | boolean | number }[];
};

test('repository settings edit persisted typed properties and handle stale changes on mobile', async ({ page }) => {
  const repository = {
    id: repoId, project_id: '00000000-0000-4000-8000-000000000041',
    owner: 'river', slug: 'renderer', description: 'Rendering project',
    visibility: 'private', archived: false, issues_enabled: true, pulls_enabled: true,
    provisioning_state: 'active', lore_remote_name: 'river/renderer', lore_remote_url: null,
    created_at: '2026-12-01T00:00:00Z',
  };
  let state: Snapshot = { revision: firstRevision, properties: [{ name: 'Stage', value: 'Experimental' }] };
  let writes = 0;
  const api = `**/api/v1/repos/${repoId}`;
  await page.route('**/api/v1/auth/me', (route) => route.fulfill({ json: {
    user: { id: ownerId, username: 'river', email: 'river@example.test' },
  } }));
  await page.route('**/api/v1/instance', (route) => route.fulfill({ json: {
    name: 'VersionLab', allow_public_registration: true, default_repository_visibility: 'private',
  } }));
  await page.route(`**/api/v1/repos/by-path${repoPath}`, (route) => route.fulfill({ json: repository }));
  await page.route(`${api}/permissions`, (route) => route.fulfill({ json: {
    can_view: true, can_write: true, can_admin: true, can_create_issue: true,
    archived: false, issues_enabled: true, pulls_enabled: true,
  } }));
  await page.route(`${api}/open-counts`, (route) => route.fulfill({ json: { open_issues: 0, open_pull_requests: 0 } }));
  await page.route(`${api}/settings?*`, (route) => route.fulfill({ json: {
    repository, owner: { id: ownerId, username: 'river' }, collaborators: [],
    storage: { storage_bytes: 0, revision_count: 0, latest_revision: '', stats_available: false },
    default_branch_supported: false,
  } }));
  await page.route(`${api}/custom-properties`, async (route) => {
    if (route.request().method() === 'GET') {
      await route.fulfill({ json: state });
      return;
    }
    const payload: Snapshot = route.request().postDataJSON();
    if (payload.revision !== state.revision) {
      await route.fulfill({ status: 409, json: { error: 'Custom properties changed; reload before saving' } });
      return;
    }
    writes++;
    state = { revision: secondRevision, properties: payload.properties };
    await route.fulfill({ json: state });
  });

  await page.setViewportSize({ width: 320, height: 780 });
  await page.goto(`${repoPath}/settings/custom-properties`);
  await expect(page.getByRole('heading', { name: 'Custom properties', exact: true })).toBeVisible({ timeout: 20_000 });
  const first = page.getByRole('group', { name: 'Property 1' });
  await expect(first.getByRole('textbox', { name: 'Value' })).toHaveValue('Experimental');
  await expect(page.getByText('Do not enter credentials or secrets.', { exact: false })).toBeVisible();

  await page.getByRole('button', { name: 'Add property' }).click();
  const second = page.getByRole('group', { name: 'Property 2' });
  await expect(second.getByRole('textbox', { name: 'Name' })).toBeFocused();
  await second.getByRole('textbox', { name: 'Name' }).fill('Weight');
  await second.getByRole('combobox', { name: 'Type' }).selectOption('number');
  await second.getByRole('textbox', { name: 'Value' }).fill('1.25');
  await page.getByRole('button', { name: 'Add property' }).click();
  const third = page.getByRole('group', { name: 'Property 3' });
  await third.getByRole('textbox', { name: 'Name' }).fill('Automation');
  await third.getByRole('combobox', { name: 'Type' }).selectOption('boolean');
  await third.getByRole('checkbox', { name: 'Value' }).check();
  await page.getByRole('button', { name: 'Save custom properties' }).click();
  await expect(page.getByText('Changes saved.')).toBeVisible();
  expect(writes).toBe(1);
  expect(state.properties).toEqual([
    { name: 'Stage', value: 'Experimental' }, { name: 'Weight', value: 1.25 }, { name: 'Automation', value: true },
  ]);
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(320);

  await page.reload();
  await expect(third.getByRole('checkbox', { name: 'Value' })).toBeChecked();
  state = { revision: '3'.repeat(64), properties: [{ name: 'Stage', value: 'Stable' }] };
  await second.getByRole('button', { name: 'Remove property 2' }).click();
  await page.getByRole('button', { name: 'Save custom properties' }).click();
  await expect(page.getByText('Custom properties changed; reload before saving')).toBeVisible();
  await page.getByRole('button', { name: 'Discard edits and reload' }).click();
  await expect(first.getByRole('textbox', { name: 'Value' })).toHaveValue('Stable');
  await expect(second).toHaveCount(0);
  expect(writes).toBe(1);
});
