import { expect, test } from '@playwright/test';
import type { Mirror, MirrorPeer } from '../../src/lib/api/repository-mirrors';

const repoId = '00000000-0000-4000-8000-000000000091';
const userId = '00000000-0000-4000-8000-000000000092';
const peerId = '00000000-0000-4000-8000-000000000093';
const branch = 'b'.repeat(32);
const release = 'c'.repeat(32);
const repo = {
  id: repoId,
  project_id: '00000000-0000-4000-8000-000000000094',
  owner: 'river',
  slug: 'renderer',
  description: 'Mirror fixture',
  visibility: 'private',
  archived: false,
  issues_enabled: true,
  pulls_enabled: true,
  provisioning_state: 'active',
  lore_remote_name: 'river/renderer',
  lore_remote_url: null,
  created_at: '2026-12-01T00:00:00Z',
};

test('production surface manages mirror destinations in the browser without showing saved secrets', async ({
  page,
  context,
  baseURL,
}) => {
  if (!baseURL) throw Error('Preview URL is required');
  await context.addCookies([{ name: 'versionlab_csrf', value: 'mirror-admin-csrf', url: baseURL }]);
  await page.setViewportSize({ width: 390, height: 844 });
  await page.emulateMedia({ colorScheme: 'dark' });
  const path = `**/api/v1/repos/${repoId}`;
  await page.route('**/api/v1/auth/me', (route) =>
    route.fulfill({ json: { user: { id: userId, username: 'river', email: 'river@example.test', is_admin: false } } }));
  await page.route('**/api/v1/instance', (route) =>
    route.fulfill({ json: { name: 'VersionLab', allow_public_registration: true, default_repository_visibility: 'private' } }));
  await page.route('**/api/v1/repos/by-path/river/renderer', (route) =>
    route.fulfill({ json: repo }));
  await page.route(`${path}/settings*`, (route) =>
    route.fulfill({
      json: {
        repository: repo,
        owner: { id: userId, username: 'river' },
        collaborators: [],
        storage: { storage_bytes: 0, revision_count: 0, latest_revision: '', stats_available: false },
        default_branch_supported: false,
      },
    }));
  await page.route(`${path}/permissions`, (route) =>
    route.fulfill({ json: { can_view: true, can_write: true, can_admin: true, can_create_issue: true, archived: false, issues_enabled: true, pulls_enabled: true } }));
  await page.route(`${path}/branch-catalog*`, (route) =>
    route.fulfill({ json: {
      branches: [
        { id: branch, name: 'main', category: '', revision: 'a'.repeat(64), current: true },
        { id: release, name: 'release', category: '', revision: 'd'.repeat(64), current: false },
      ],
      default_id: branch,
      can_publish: true,
    } }));
  await page.route(`${path}/open-counts`, (route) =>
    route.fulfill({ json: { open_issues: 0, open_pull_requests: 0 } }));
  await page.route('**/api/v1/user/work/recent', (route) => route.fulfill({ status: 204 }));

  let canManagePeers = false;
  let peer: MirrorPeer | undefined;
  let posts = 0;
  const mappings: Mirror[] = [];
  await page.route(`${path}/mirrors`, (route) => {
    if (route.request().method() === 'POST') {
      expect(route.request().headers()['x-csrf-token']).toBe('mirror-admin-csrf');
      const input = route.request().postDataJSON();
      expect(input).toEqual({
        local_branch: mappings.length ? release : branch,
        peer_ref: peerId, peer_branch: mappings.length ? 'stable/1.0' : 'Dev',
        direction: 'pull', overwrite: false, replay: false, interval_minutes: 60, enabled: true,
      });
      const mapping = { ...input, id: `mapping-${mappings.length + 1}`, running: false, status: 'pending' };
      mappings.push(mapping);
      return route.fulfill({ status: 201, json: mapping });
    }
    return route.fulfill({ json: { available: !!peer, can_manage_peers: canManagePeers, can_add_lore_peer: canManagePeers, peers: peer ? [peer] : [], mirrors: mappings } });
  });
  await page.route(`${path}/mirrors/mapping-*`, (route) => {
    expect(route.request().method()).toBe('DELETE');
    const id = route.request().url().split('/').at(-1);
    mappings.splice(mappings.findIndex((mapping) => mapping.id === id), 1);
    return route.fulfill({ status: 204 });
  });
  await page.route(`${path}/mirrors/peers`, (route) => {
    expect(route.request().method()).toBe('POST');
    expect(route.request().headers()['x-csrf-token']).toBe('mirror-admin-csrf');
    expect(route.request().postDataJSON()).toEqual({
      label: 'Off-site test',
      kind: 'git',
      url: 'https://code.example.test/team/project.git',
      branch: '',
      username: 'mirror',
      secret: 'test-fixture-not-a-secret',
      lfs_allowed_origins: ['https://storage.example.test'],
    });
    posts++;
    peer = { id: peerId, label: 'Off-site test', kind: 'git', branch: '', managed: true };
    return route.fulfill({ status: 201, json: peer });
  });
  await page.route(`${path}/mirrors/peers/${peerId}`, (route) => {
    expect(route.request().method()).toBe('DELETE');
    expect(route.request().headers()['x-csrf-token']).toBe('mirror-admin-csrf');
    peer = undefined;
    return route.fulfill({ status: 204 });
  });

  await page.goto('/river/renderer/settings/mirrors');
  await expect(page.getByText('Mirroring is not enabled', { exact: false })).toBeVisible();
  const add = page.getByRole('button', { name: 'Add mirror destination' });
  await expect(add).toHaveCount(0);
  canManagePeers = true;
  await page.getByRole('button', { name: 'Refresh status' }).click();
  await add.click();
  const save = page.getByRole('button', { name: 'Save destination' });
  await expect(save).toBeDisabled();
  await page.getByLabel('Repository type').selectOption('lore');
  await expect(page.getByLabel('Remote Lore branch ID')).toBeVisible();
  await expect(page.getByLabel('Remote Lore repository ID')).toBeVisible();
  await page.getByLabel('Lore access token').fill('previous-selection-fixture');
  await page.getByLabel('Repository type').selectOption('git');
  await expect(page.getByLabel('Git access token or password')).toHaveValue('');
  await page.getByLabel('Destination name').fill('Off-site test');
  await page.getByLabel('Repository URL').fill('https://mirror:unsafe@code.example.test/team/project.git');
  await expect(page.getByLabel('Remote Git branch')).toHaveCount(0);
  await expect(save).toBeDisabled();
  await page.getByLabel('Repository URL').fill('https://code.example.test/team/project.git');
  await page.getByLabel('Git username').fill('mirror');
  await expect(save).toBeDisabled();
  await page.getByLabel('Git access token or password').fill('test-fixture-not-a-secret');
  await page.getByText('Advanced: Git LFS storage').click();
  await page.getByLabel('Additional Git LFS HTTPS origins').fill('https://storage.example.test');
  await expect(save).toBeEnabled();
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(390);
  await save.click();
  await expect(page.getByText('Off-site test added.', { exact: false })).toBeVisible();
  await expect(page.getByLabel('Git access token or password')).toHaveCount(0);
  await expect(page.getByText('test-fixture-not-a-secret')).toHaveCount(0);
  expect(posts).toBe(1);

  const map = page.getByRole('button', { name: 'Map branch on Off-site test' });
  await map.click();
  await expect(page.getByLabel('Destination', { exact: true })).toHaveValue(peerId);
  await page.getByLabel('Local Lore branch').selectOption(branch);
  await page.getByLabel('Remote Git branch').fill('Dev');
  await page.getByRole('button', { name: 'Create mapping' }).click();
  await expect(page.getByRole('heading', { name: 'Dev → main' })).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(390);

  await page.setViewportSize({ width: 1440, height: 960 });
  await page.emulateMedia({ colorScheme: 'light' });
  await map.click();
  await expect(page.getByLabel('Local Lore branch').locator('option', { hasText: 'main' })).toHaveCount(0);
  await page.getByLabel('Local Lore branch').selectOption(release);
  await page.getByLabel('Remote Git branch').fill('stable/1.0');
  await page.getByRole('button', { name: 'Create mapping' }).click();
  await expect(page.getByRole('heading', { name: 'stable/1.0 → release' })).toBeVisible();
  await expect(page.getByRole('heading', { name: 'Dev → main' })).toBeVisible();
  expect(posts).toBe(1);
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(1440);
  for (const heading of ['Dev → main', 'stable/1.0 → release']) {
    const row = page.getByRole('listitem').filter({ has: page.getByRole('heading', { name: heading }) });
    await row.getByRole('button', { name: 'Remove', exact: true }).click();
    await row.getByRole('button', { name: 'Confirm removal' }).click();
    await expect(row).toHaveCount(0);
  }
  await page.getByRole('button', { name: 'Remove destination', exact: true }).click();
  await page.getByRole('button', { name: 'Confirm destination removal' }).click();
  await expect(page.getByText('Off-site test removed', { exact: false })).toBeVisible();
  await expect(page.getByRole('button', { name: 'Add branch mapping', exact: true })).toHaveCount(0);
});
