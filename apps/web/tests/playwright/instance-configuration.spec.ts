import { expect, type Page, test } from './fixture';

import type {
  ConfigurationSetting,
  ConfigurationValue,
  InstanceConfiguration,
} from '../../src/lib/api/instance-configuration';

const endpoint = '**/api/v1/admin/configuration';

async function openSection(page: Page, category: string, section: string) {
  const nav = page.getByRole('navigation', { name: 'Instance management' });
  const mobile = nav.getByRole('button', { name: /^Admin navigation/ });
  const link = nav.getByRole('link', { name: category, exact: true, includeHidden: true });
  if (await link.getAttribute('aria-current') !== 'page') {
    if (await mobile.isVisible() && await mobile.getAttribute('aria-expanded') === 'false') await mobile.click();
    await link.click();
  }
  const panel = page.getByRole('button', { name: section, exact: true });
  await expect(panel).toBeVisible();
  if (await panel.getAttribute('aria-expanded') === 'false') await panel.click();
}

const base = {
  source: 'toml',
  editable: true,
  sensitive: false,
  restart_required: false,
  restart_pending: false,
} as const;

const exampleSettings: ConfigurationSetting[] = [
  {
    ...base,
    key: 'instance.themes',
    section: 'instance',
    label: 'Theme catalog',
    type: 'string',
    description: 'Theme choices and visual tokens. Manage these in Appearance → Themes.',
    value: JSON.stringify({ default: 'sourcelab', enabled: ['sourcelab'], enforced: false, custom: [] }),
  },
  {
    ...base,
    key: 'ci.runner_claims_enabled',
    section: 'ci',
    label: 'Allow runners to claim new CI work',
    type: 'boolean',
    description: 'Pause new assignments for SourceLab-managed pipelines and revision checks.',
    value: true,
    default: true,
  },
  {
    ...base,
    key: 'instance.name',
    section: 'instance',
    label: 'Instance name',
    type: 'string',
    description: 'The public name shown in this SourceLab instance’s header.',
    value: 'Northstar Forge',
    default: 'SourceLab',
    constraints: '1–120 characters',
  },
  {
    ...base,
    key: 'authentication.allow_public_registration',
    section: 'authentication',
    label: 'Public registration',
    type: 'boolean',
    description: 'Allow visitors to create SourceLab accounts.',
    value: false,
    default: true,
  },
  {
    ...base,
    key: 'server.bind_address',
    section: 'server',
    label: 'HTTP listen address',
    type: 'string',
    description:
      "IP address or hostname and TCP port for SourceLab's web and API server.",
    constraints:
      'Host and port; use [address]:port for IPv6. Port 0 selects an available port.',
    value: '0.0.0.0:8080',
    default: '0.0.0.0:8080',
    source: 'environment',
    environment: 'SOURCELAB_GO_ADDR',
    read_only_reason: 'SOURCELAB_GO_ADDR overrides the TOML value. Remove the override and recreate the container or restart the service to edit it here.',
    restart_required: true,
    editable: false,
  },
  {
    ...base,
    key: 'server.public_url',
    section: 'server',
    label: 'Public web URL',
    type: 'string',
    description:
      'Externally reachable URL. Also supplies defaults for cookie security and advertised Lore authentication URLs. Empty derives local Lore endpoints from the listener.',
    value: 'https://forge.example.test',
    default: 'http://localhost:8080',
    constraints: 'An HTTP(S) URL or empty for local development.',
    restart_required: true,
  },
  {
    ...base,
    key: 'server.web_directory',
    section: 'server',
    label: 'Frontend assets directory',
    description:
      'Directory containing the compiled web application. Empty runs the API without static frontend assets.',
    type: 'string',
    value: '/opt/sourcelab/web',
    read_only_reason: 'SourceLab loads its web assets from this directory at startup. A wrong path can take the web interface offline. Edit it in the server’s TOML file.',
    default: '/opt/sourcelab/web',
    editable: false,
    restart_required: true,
  },
  {
    ...base,
    key: 'database.url',
    section: 'database',
    label: 'Database URL',
    type: 'string',
    description: 'SourceLab database connection string.',
    read_only_reason: 'This is a credential or secret-file setting. SourceLab keeps its value out of the browser; manage it on the server.',
    editable: false,
    sensitive: true,
    restart_required: true,
  },
  {
    ...base,
    key: 'lore_storage.backend',
    section: 'lore_storage',
    label: 'Lore repository storage backend',
    type: 'string',
    description: 'Storage for native Lore repositories.',
    value: 'aws',
    default: 'local',
    choices: ['local', 'aws'],
    read_only_reason: 'Changing backends does not migrate repositories. Edit it in the server’s TOML file.',
    editable: false,
    restart_required: true,
  },
  {
    ...base,
    key: 'packages.storage_root',
    section: 'packages',
    label: 'Package storage directory',
    type: 'string',
    description: 'Storage for repository packages.',
    value: '/data/packages',
    editable: false,
    restart_required: true,
  },
  {
    ...base,
    key: 'registry.signing_key_file',
    section: 'registry',
    label: 'OCI token signing key file',
    type: 'string',
    description: 'Restricted registry signing key.',
    read_only_reason: 'SourceLab keeps its value out of the browser.',
    sensitive: true,
    editable: false,
    restart_required: true,
  },
  {
    ...base,
    key: 'lore.port',
    section: 'lore',
    label: 'Lore native port',
    type: 'integer',
    description: 'Port used by the official Lore server.',
    constraints: '1–65535',
    value: 41337,
    default: 41337,
    restart_required: true,
  },
  {
    ...base,
    key: 'security.allowed_origins',
    section: 'security',
    label: 'Allowed web origins',
    type: 'list',
    description: 'Extra origins trusted by the HTTP server.',
    read_only_reason: 'A wrong list can block sign-in and saves. Edit it in the server’s TOML file.',
    value: ['https://forge.example.test'],
    default: [],
    restart_required: true,
    editable: false,
  },
  {
    ...base,
    key: 'repositories.default_visibility',
    section: 'repositories',
    label: 'Default repository visibility',
    type: 'string',
    description: 'Initial visibility for new managed repositories.',
    value: 'private',
    default: 'private',
    constraints: 'public or private.',
    choices: ['private', 'public'],
  },
  {
    ...base,
    key: 'preview_plugins.media',
    section: 'preview_plugins',
    label: 'Audio and video preview',
    description: 'Play pinned audio and video files in the repository viewer.',
    type: 'boolean',
    value: false,
    default: false,
  },
  {
    ...base,
    key: 'mirroring.peer_manifest',
    section: 'mirroring',
    label: 'Repository mirror peer manifest',
    description: 'Optional catalogue of approved Git and Lore peers.',
    constraints: 'In the browser: a .toml filename or blank.',
    type: 'string',
    value: '',
    default: '',
  },
];

type Patch = {
  revision: string;
  changes: Record<string, ConfigurationValue>;
};

async function mockSignedInInstance(page: Page, admin = true, lockVisibility = false) {
  let requests = 0;
  let conflict = false;
  let configurationDenial = 0;
  const patches: Patch[] = [];
  let config: InstanceConfiguration = {
    revision: 'rev-1',
    settings: exampleSettings.map((setting) =>
      lockVisibility && setting.key === 'repositories.default_visibility'
        ? {
            ...setting,
            value: 'public',
            source: 'environment',
            environment: 'SOURCELAB_DEFAULT_REPOSITORY_VISIBILITY',
            editable: false,
          }
        : setting,
    ),
  };

  await page.route('**/api/v1/auth/me', (route) =>
    route.fulfill({
      json: {
        user: {
          id: '00000000-0000-4000-8000-000000000001',
          username: admin ? 'admin' : 'member',
          email: 'example@source.example.test',
          is_admin: admin,
        },
      },
    }),
  );

  await page.route('**/api/v1/instance', (route) =>
    route.fulfill({
      json: {
        name: config.settings.find((item) => item.key === 'instance.name')
          ?.value,
        allow_public_registration: false,
        default_repository_visibility: 'public',
      },
    }),
  );
  await page.route('**/api/v1/user/repository-destinations', (route) =>
    route.fulfill({
      json: [{
        id: '00000000-0000-4000-8000-000000000002',
        team_id: '00000000-0000-4000-8000-000000000003',
        name: 'Northstar',
        team_name: 'Northstar',
        team_slug: 'northstar',
        personal_default: false,
        slug: 'northstar',
        created_at: '2026-01-01T00:00:00Z',
      }],
    }),
  );

  await page.route('**/api/v1/admin/announcements?*', route => route.fulfill({ json: { items: [], next_offset: null } }));

  await page.route(endpoint, (route) => {
    requests++;
    const request = route.request();
    if (!admin)
      return route.fulfill({
        status: 403,
        json: { error: 'Administrator access required' },
      });
    if (configurationDenial) return route.fulfill({
      status: configurationDenial,
      json: { error: configurationDenial === 401 ? 'Sign in required' : 'Administrator access required' },
    });
    if (request.method() !== 'PATCH') return route.fulfill({ json: config });
    expect(request.headers()['x-csrf-token']).toBe('example-csrf');
    const patch = request.postDataJSON() as Patch;
    patches.push(patch);
    if (conflict || patch.revision !== config.revision) {
      return route.fulfill({
        status: 409,
        json: { error: 'Configuration changed. Reload before saving.' },
      });
    }
    config = {
      revision: 'rev-2',
      settings: config.settings.map((setting) => {
        const value = patch.changes[setting.key];
        if (value === undefined) return setting;
        const initial = exampleSettings.find(({ key }) => key === setting.key)?.value;
        const pending = setting.restart_required && value !== initial;
        return { ...setting, value, restart_pending: pending, running_value: pending ? initial : undefined };
      }),
    };
    return route.fulfill({ json: config });
  });

  return {
    patches,
    requests: () => requests,
    deny: (status: number) => { configurationDenial = status; },
    conflict: () => {
      conflict = true;
    },
  };
}

for (const colorScheme of ['dark', 'light'] as const) {
  for (const width of [360, 1280]) {
    test.describe(`instance configuration at ${width}px in ${colorScheme}`, () => {
      test.use({
        viewport: { width, height: width === 360 ? 844 : 900 },
        colorScheme,
      });
      test('change history loads on demand and navigates older entries', async ({
        page,
      }) => {
        await mockSignedInInstance(page);
        const cursors: Array<string | null> = [];
        const keys: Array<string | null> = [];
        await page.route(`${endpoint}/history*`, async (route) => {
          const params = new URL(route.request().url()).searchParams;
          const before = params.get('before');
          const key = params.get('setting_key');
          cursors.push(before);
          keys.push(key);
          if (key) {
            expect(key).toBe('instance.name');
            await route.fulfill({ json: {
              entries: [{
                id: '1', actor_id: 'admin-fixture', source: 'compatibility_api', outcome: 'pending',
                setting_keys: ['instance.name'], occurred_at: '2026-12-11T17:02:00Z',
              }],
            } });
            return;
          }
          await route.fulfill({
            json: {
              entries: [{
                id: before ? '1' : '2',
                actor_id: 'admin-fixture',
                actor_username: 'fixture-admin',
                source: before ? 'compatibility_api' : 'configuration_api',
                outcome: before ? 'pending' : 'saved',
                setting_keys: [before ? 'instance.name' : 'repositories.default_visibility'],
                occurred_at: '2026-12-11T17:02:00Z',
              }],
              next_before: before ? undefined : '2',
            },
          });
        });
        await page.goto('/admin/settings');
        const toggle = page.getByText('Configuration change history', { exact: true });
        await expect(toggle).toBeVisible();
        expect(cursors).toEqual([]);
        await toggle.click();
        const list = page.getByRole('list', { name: 'Configuration changes', exact: true });
        await expect(list.getByText('Saved', { exact: true })).toBeVisible();
        await expect(list.getByText('repositories.default_visibility', { exact: true })).toBeVisible();
        await page.getByRole('button', { name: 'Load older changes' }).click();
        await expect(list.getByText('Not confirmed', { exact: true })).toBeVisible();
        await expect(list.getByText('Compatibility settings API', { exact: true })).toBeVisible();
        expect(cursors).toEqual([null, '2']);
        const filters = page.getByRole('form', { name: 'Filter configuration changes' });
        await filters.getByLabel('Setting key').fill(' instance.name ');
        await filters.getByRole('button', { name: 'Apply filters' }).click();
        await expect(list.getByText('instance.name', { exact: true })).toBeVisible();
        await expect(list.getByText('repositories.default_visibility', { exact: true })).toHaveCount(0);
        await expect(page.getByRole('button', { name: 'Load older changes' })).toHaveCount(0);
        expect(cursors).toEqual([null, '2', null]);
        expect(keys).toEqual([null, null, 'instance.name']);
        await filters.getByRole('button', { name: 'Clear filters' }).click();
        await expect(list.getByText('repositories.default_visibility', { exact: true })).toBeVisible();
        await expect(filters.getByLabel('Setting key')).toHaveValue('');
        expect(keys.at(-1)).toBeNull();
        expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
      });
      test('production surface clears change history only when access is lost', async ({
        page,
      }) => {
        await mockSignedInInstance(page);
        let status = 200;
        await page.route(`${endpoint}/history*`, (route) => {
          if (status !== 200) {
            const error = status === 503 ? 'History temporarily unavailable'
              : status === 401 ? 'Sign in required' : 'Administrator access required';
            return route.fulfill({ status, json: { error } });
          }
          return route.fulfill({
            json: {
              entries: [{
                id: '2',
                actor_id: 'admin-fixture',
                actor_username: 'fixture-admin',
                source: 'configuration_api',
                outcome: 'saved',
                setting_keys: ['repositories.default_visibility'],
                occurred_at: '2026-12-11T17:02:00Z',
              }],
              next_before: '2',
            },
          });
        });
        await page.goto('/admin/settings');
        await page.getByText('Configuration change history', { exact: true }).click();
        const list = page.getByRole('list', { name: 'Configuration changes', exact: true });
        const refresh = page.getByRole('button', { name: 'Refresh history' });
        const older = page.getByRole('button', { name: 'Load older changes' });
        await expect(list).toBeVisible();
        status = 503;
        await refresh.click();
        await expect(page.getByText('History temporarily unavailable')).toBeVisible();
        await expect(list).toBeVisible();
        await expect(older).toBeVisible();
        for (const denied of [403, 401]) {
          status = denied;
          await refresh.click();
          await expect(page.getByText(denied === 401
            ? 'Sign in required' : 'Administrator access required', { exact: true })).toBeVisible();
          await expect(list).toHaveCount(0);
          await expect(older).toHaveCount(0);
          status = 200;
          await refresh.click();
          await expect(list).toBeVisible();
        }
      });
      test('server settings clear the editor when access is denied', async ({ page, context, baseURL }) => {
        const instance = await mockSignedInInstance(page);
        if (!baseURL) throw new Error('Preview server URL is required');
        await context.addCookies([{ name: 'sourcelab_csrf', value: 'example-csrf', url: baseURL }]);
        await page.goto('/admin/settings');
        const editor = page.getByRole('textbox', { name: 'Instance name', exact: true });
        const original = 'Northstar Forge';
        await expect(editor).toHaveValue(original);
        await editor.fill('Unsaved instance name');
        instance.deny(403);
        await page.getByRole('button', { name: 'Save changes' }).click();
        await expect(page.getByRole('alert')).toHaveText('Administrator access required');
        await expect(editor).toHaveCount(0);
        await expect(page.getByRole('button', { name: 'Save changes' })).toHaveCount(0);
        await expect(page.getByText('Configuration change history', { exact: true })).toHaveCount(0);

        const retry = page.getByRole('button', { name: 'Try again' });
        instance.deny(0);
        await retry.click();
        await expect(editor).toHaveValue(original);
        instance.deny(401);
        await page.getByRole('button', { name: 'Reload', exact: true }).click();
        await expect(page.getByRole('alert')).toHaveText('Sign in required');
        await expect(editor).toHaveCount(0);
        await expect(retry).toBeVisible();
      });
      test('production surface displays SourceLab server controls without overflow', async ({
        page,
      }) => {
        await mockSignedInInstance(page);
        await page.goto('/admin/settings');
        await expect(
          page.getByRole('heading', { name: 'Server settings' }),
        ).toBeVisible();
        const userMenu = page.getByRole('button', {
          name: 'Account menu for admin',
        });
        await userMenu.click();
        await expect(
          page.getByRole('menuitem', { name: 'Administration', exact: true }),
        ).toHaveAttribute('href', '/admin');
        await page.keyboard.press('Escape');
        await expect(
          page.getByRole('link', { name: 'Northstar Forge home' }),
        ).toBeVisible();
        await expect(page.getByRole('textbox', { name: 'Instance name', exact: true })).toHaveValue(
          'Northstar Forge',
        );
        await expect(page.getByText('Applies immediately')).toBeVisible();
        await expect(page.getByRole('complementary')).toHaveCount(1);
        await expect(page.getByRole('combobox', { name: 'Configuration section' })).toHaveCount(0);
        await openSection(page, 'Network and Lore', 'Server');
        const searchBounds = await page.getByRole('searchbox', { name: 'Find a setting' }).boundingBox();
        const accordionBounds = await page.getByRole('region', { name: 'Server', exact: true }).boundingBox();
        expect(accordionBounds?.x).toBe(searchBounds?.x);
        expect(accordionBounds?.width).toBe(searchBounds?.width);
        await expect(
          page.getByText('Environment override', { exact: true }),
        ).toBeVisible();
        await expect(page.getByText('Read-only', { exact: true })).toHaveCount(
          2,
        );
        await expect(
          page.getByText('SOURCELAB_GO_ADDR overrides the TOML value.', { exact: false }),
        ).toBeVisible();
        await expect(
          page.getByText('A wrong path can take the web interface offline.', { exact: false }),
        ).toBeVisible();
        await expect(
          page.getByText('0.0.0.0:8080', { exact: true }),
        ).toBeVisible();
        await expect(
          page.getByRole('textbox', { name: 'HTTP listen address' }),
        ).toHaveCount(0);
        await expect(page.getByText('Requires restart').first()).toBeVisible();
        await expect(
          page.getByRole('textbox', { name: 'Public web URL' }),
        ).toHaveValue('https://forge.example.test');

        const dimensions = await page.evaluate(() => [
          document.documentElement.scrollWidth,
          document.documentElement.clientWidth,
        ]);
        expect(dimensions[0]).toBe(dimensions[1]);
        const captureDir = process.env.SOURCELAB_CONFIGURATION_CAPTURE;
        if (captureDir) {
          if (width === 360)
            await page
              .getByRole('heading', { name: 'Server', exact: true })
              .scrollIntoViewIfNeeded();
          await page.screenshot({
            path: `${captureDir}/server-settings-${colorScheme}-${width}.png`,
            animations: 'disabled',
          });
        }
      });
    });
  }
}

test('unsaved server settings survive cancelled departures, not explicit discard', async ({ page }) => {
  const instance = await mockSignedInInstance(page);
  await page.goto('/admin/settings');
  const name = page.getByRole('textbox', { name: 'Instance name', exact: true });
  await name.fill('Unsaved title');

  // In-page category changes and searches keep the same draft with no prompt.
  await openSection(page, 'Network and Lore', 'Server');
  await page.goBack();
  await expect(name).toHaveValue('Unsaved title');
  await page.goForward();
  await page.getByLabel('Find a setting').fill('instance.name');
  await expect(name).toHaveValue('Unsaved title');
  const away = page.locator('.summary').getByRole('link', { name: 'Announcements', exact: true });
  const observed: string[] = [];
  page.on('dialog', async dialog => { observed.push(dialog.type()); await dialog.dismiss(); });
  await away.click();
  await expect(name).toHaveValue('Unsaved title', { timeout: 3000 });
  await expect.poll(() => observed).toEqual(['confirm']);
  await page.evaluate(() => { setTimeout(() => location.reload(), 0); });
  await expect.poll(() => observed).toEqual(['confirm', 'beforeunload']);
  await expect(name).toHaveValue('Unsaved title');
  await page.getByRole('button', { name: 'Discard and reload' }).click();
  await expect(name).toHaveValue('Northstar Forge');
  await away.click();
  await expect(page).toHaveURL(/\/admin\/announcements$/);
  expect(observed).toEqual(['confirm', 'beforeunload']);
  expect(instance.patches).toEqual([]);
});

test('leaving server settings can discard a draft; saved settings leave without prompting', async ({ page, context, baseURL }) => {
  const instance = await mockSignedInInstance(page);
  if (!baseURL) throw new Error('Preview server URL is required');
  await context.addCookies([{ name: 'sourcelab_csrf', value: 'example-csrf', url: baseURL }]);
  await page.goto('/admin/settings');
  const name = page.getByRole('textbox', { name: 'Instance name', exact: true });
  const away = page.locator('.summary').getByRole('link', { name: 'Announcements', exact: true });
  const observed: string[] = [];
  page.on('dialog', async dialog => { observed.push(dialog.type()); await dialog.accept(); });
  await name.fill('Temporary');
  await away.click();
  await expect(page).toHaveURL(/\/admin\/announcements$/);
  await expect.poll(() => observed).toEqual(['confirm']);
  await page.goBack();
  await expect(name).toHaveValue('Northstar Forge');
  await name.fill('Saved title');
  await page.getByRole('button', { name: 'Save changes' }).click();
  await expect(page.getByText('Configuration saved and applied.')).toBeVisible();
  await away.click();
  await expect(page).toHaveURL(/\/admin\/announcements$/);
  await expect.poll(() => observed).toEqual(['confirm']);
  expect(instance.patches).toEqual([{ revision: 'rev-1', changes: { 'instance.name': 'Saved title' } }]);
});

test('production surface submits live and restart changes, safely handles conflicts and hides secrets', async ({
  page,
  context,
  baseURL,
}) => {
  const instance = await mockSignedInInstance(page);
  if (!baseURL) throw new Error('Preview server URL is required');
  await context.addCookies([
    { name: 'sourcelab_csrf', value: 'example-csrf', url: baseURL },
  ]);
  await page.goto('/admin/settings');
  const restartBanner = page.getByRole('heading', {
    name: 'Instance restart required',
  });
  await expect(restartBanner).toHaveCount(0);
  await page.getByRole('textbox', { name: 'Instance name', exact: true }).fill('New forge name');
  await openSection(page, 'Network and Lore', 'Server');
  await page
    .getByLabel('Public web URL', { exact: true })
    .fill('https://new.example.test');
  await page.getByRole('button', { name: 'Save changes' }).click();
  await expect(
    page.getByText('Configuration saved.', { exact: false }),
  ).toBeVisible();
  expect(instance.patches).toEqual([
    {
      revision: 'rev-1',
      changes: {
        'instance.name': 'New forge name',
        'server.public_url': 'https://new.example.test',
      },
    },
  ]);
  await expect(
    page.getByRole('link', { name: 'New forge name home' }),
  ).toBeVisible();
  await expect(
    page.getByText('Restart pending', { exact: true }),
  ).toBeVisible();
  await expect(page.getByText('1 pending restart')).toBeVisible();
  await expect(page.getByText('Currently running: https://forge.example.test', { exact: true })).toBeVisible();
  await expect(page.getByText('After restart: https://new.example.test', { exact: true })).toBeVisible();
  await expect(restartBanner).toBeVisible();
  await page.reload();
  await expect(restartBanner).toBeVisible();
  await openSection(page, 'Network and Lore', 'Server');
  await page.getByRole('button', { name: 'Reload', exact: true }).click();
  await expect(page.getByLabel('Public web URL', { exact: true })).toHaveValue(
    'https://new.example.test',
  );

  instance.conflict();
  await page
    .getByLabel('Public web URL', { exact: true })
    .fill('https://conflict.example.test');
  await page.getByRole('button', { name: 'Save changes' }).click();
  await expect(page.getByRole('alert')).toHaveText(
    'Configuration changed. Reload before saving.',
  );
  await expect(page.getByLabel('Public web URL', { exact: true })).toHaveValue(
    'https://conflict.example.test',
  );
  await page.getByRole('button', { name: 'Discard and reload' }).click();
  await expect(page.getByLabel('Public web URL', { exact: true })).toHaveValue(
    'https://new.example.test',
  );

  await page.getByLabel('Find a setting').fill('database');
  await expect(page.getByText('Hidden', { exact: true })).toBeVisible();
  await expect(page.getByRole('textbox', { name: 'Database URL' })).toHaveCount(
    0,
  );
  await page.getByLabel('Find a setting').fill('query with no matching field');
  await expect(
    page.getByText('No settings found.', { exact: false }),
  ).toBeVisible();
});

test('production surface saves a restart-only setting on mobile and clears the banner after reverting it', async ({
  page,
  context,
  baseURL,
}) => {
  if (!baseURL) throw new Error('Preview server URL is required');
  await page.setViewportSize({ width: 360, height: 844 });
  const instance = await mockSignedInInstance(page);
  await context.addCookies([
    { name: 'sourcelab_csrf', value: 'example-csrf', url: baseURL },
  ]);
  await page.goto('/admin/settings');
  const banner = page.getByRole('heading', {
    name: 'Instance restart required',
  });
  const save = page.getByRole('button', { name: 'Save changes' });
  await openSection(page, 'Network and Lore', 'Lore');
  const port = page.getByRole('textbox', { name: 'Lore native port' });
  await expect(port).toBeEditable();
  await port.fill('41340');
  await expect(banner).toHaveCount(0);
  await save.click();
  await expect(banner).toBeVisible();
  await expect(port).toHaveValue('41340');
  await expect(page.getByText('Currently running: 41337', { exact: true })).toBeVisible();
  await expect(page.getByText('After restart: 41340', { exact: true })).toBeVisible();
  expect(instance.patches[0]?.changes).toEqual({ 'lore.port': 41340 });
  await port.fill('41337');
  await save.click();
  await expect(page.getByText(/^Currently running:/)).toHaveCount(0);
  await expect(
    page.getByText('Configuration saved and applied.'),
  ).toBeVisible();
  await expect(banner).toHaveCount(0);
});

test('production surface does not request server configuration for a normal member', async ({
  page,
}) => {
  const instance = await mockSignedInInstance(page, false);
  await page.goto('/admin/settings');
  await expect(page.getByRole('alert')).toHaveText(
    'Only an instance administrator can manage server settings.',
  );
  expect(instance.requests()).toBe(0);
  await page.getByRole('button', { name: 'Account menu for member' }).click();
  await expect(
    page.getByRole('menuitem', { name: 'Administration', exact: true }),
  ).toHaveCount(0);
});

test('production surface respects public instance branding, registration policy, and repository defaults', async ({
  page,
  context,
}) => {
  await mockSignedInInstance(page, false);
  await page.goto('/repositories/new');
  await expect(
    page.getByRole('link', { name: 'Northstar Forge home' }),
  ).toBeVisible();
  await expect(
    page.getByRole('combobox', { name: 'Repository visibility' }),
  ).toHaveValue('public');
  await page
    .getByRole('combobox', { name: 'Repository visibility' })
    .selectOption('private');
  await expect(
    page.getByRole('combobox', { name: 'Repository visibility' }),
  ).toHaveValue('private');

  const anonymousPage = await context.newPage();
  await mockSignedInInstance(anonymousPage, false);
  await anonymousPage.route('**/api/v1/auth/me', (route) =>
    route.fulfill({ status: 401, json: { error: 'Unauthenticated' } }),
  );
  await anonymousPage.goto('/');
  await expect(
    anonymousPage.getByRole('link', { name: 'Northstar Forge home' }),
  ).toBeVisible();
  await expect(
    anonymousPage.getByRole('link', { name: 'Create your account' }),
  ).toHaveCount(0);
  await anonymousPage.goto('/register');
  await expect(anonymousPage.getByRole('status')).toHaveText(
    'Registration is disabled on this instance. Contact an administrator if you need an account.',
  );
  await expect(
    anonymousPage.getByRole('button', { name: 'Create account' }),
  ).toHaveCount(0);
});

test('production surface explains locked security settings without revealing secrets', async ({ page }) => {
  await mockSignedInInstance(page);
  await page.goto('/admin/settings');
  await openSection(page, 'Account and access', 'Security');
  await expect(page.getByText('A wrong list can block sign-in and saves.', { exact: false })).toBeVisible();
  await expect(page.getByRole('textbox', { name: 'Allowed web origins' })).toHaveCount(0);
  await openSection(page, 'Backups and recovery', 'Database');
  await expect(page.getByText('SourceLab keeps its value out of the browser', { exact: false })).toBeVisible();
  await expect(page.getByText('Hidden', { exact: true })).toBeVisible();
  await expect(page.getByRole('textbox', { name: 'Database URL' })).toHaveCount(0);
});

for (const [width, colorScheme] of [[390, 'dark'], [1440, 'light']] as const) {
  test(`storage settings distinguish Lore, packages and the registry at ${width}px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 844 });
    await page.emulateMedia({ colorScheme });
    await mockSignedInInstance(page);
    await page.goto('/admin/settings?section=packages');
    await openSection(page, 'Storage backends', 'Packages');
    await expect(page.getByText('Package storage directory')).toBeVisible();
    await openSection(page, 'Storage backends', 'Lore repository storage');
    await expect(page.getByText('Changing backends does not migrate repositories.', { exact: false })).toBeVisible();
    await expect(page.getByText('S3 and DynamoDB', { exact: true })).toBeVisible();
    await expect(page.getByText('Default: Local filesystem', { exact: true })).toBeVisible();
    await expect(page.getByRole('combobox', { name: 'Lore repository storage backend' })).toHaveCount(0);
    await openSection(page, 'Storage backends', 'Container registry');
    await expect(page.getByText('Its storage is configured in the registry', { exact: false })).toBeVisible();
    await expect(page.getByText('OCI token signing key file')).toBeVisible();
    await expect(page.getByRole('textbox', { name: 'OCI token signing key file' })).toHaveCount(0);
    await expect(page.getByText('Hidden', { exact: true })).toBeVisible();
  });
}

test('default repository visibility uses a dropdown, saves, and survives reloading server settings', async ({
  page,
  context,
  baseURL,
}) => {
  if (!baseURL) throw new Error('Preview server URL is required');
  const instance = await mockSignedInInstance(page);
  await context.addCookies([
    { name: 'sourcelab_csrf', value: 'example-csrf', url: baseURL },
  ]);
  await page.setViewportSize({ width: 360, height: 844 });
  await page.goto('/admin/settings');
  await openSection(page, 'Repository policies', 'Repositories');
  const visibility = page.getByRole('combobox', { name: 'Default repository visibility' });
  await expect(visibility).toHaveValue('private');
  await expect(visibility.getByRole('option')).toHaveText(['Private', 'Public']);
  await expect(page.getByRole('textbox', { name: 'Default repository visibility' })).toHaveCount(0);
  await visibility.selectOption('public');
  await page.getByRole('button', { name: 'Save changes' }).click();
  await expect(page.getByText('Configuration saved and applied.')).toBeVisible();
  expect(instance.patches[0]?.changes).toEqual({ 'repositories.default_visibility': 'public' });
  await page.reload();
  await openSection(page, 'Repository policies', 'Repositories');
  await expect(visibility).toHaveValue('public');
});

test('environment-controlled repository visibility has no editable dropdown', async ({ page }) => {
  const instance = await mockSignedInInstance(page, true, true);
  await page.goto('/admin/settings');
  await openSection(page, 'Repository policies', 'Repositories');
  await expect(page.getByRole('combobox', { name: 'Default repository visibility' })).toHaveCount(0);
  await expect(page.getByText('SOURCELAB_DEFAULT_REPOSITORY_VISIBILITY', { exact: true })).toBeVisible();
  await expect(page.getByText('Read-only', { exact: true })).toBeVisible();
  expect(instance.patches).toHaveLength(0);
});

test('the instance Mirroring section saves and clears a live catalogue selection', async ({
  page,
  context,
  baseURL,
}) => {
  const fixture = await mockSignedInInstance(page);
  await context.addCookies([
    { name: 'sourcelab_csrf', value: 'example-csrf', url: baseURL },
  ]);
  await page.setViewportSize({ width: 390, height: 850 });
  await page.goto('/admin/settings');
  await openSection(page, 'Repository policies', 'Mirroring');
  const field = page.getByRole('textbox', { name: 'Repository mirror peer manifest' });
  await expect(field).toBeEditable();
  await expect(page.getByRole('region', { name: 'Mirroring', exact: true }).getByText('Applies immediately', { exact: true })).toBeVisible();
  const save = page.getByRole('button', { name: 'Save changes' });

  await field.fill('approved.toml');
  await save.click();
  await expect(save).toBeDisabled();
  await expect(page.getByText('No unsaved changes', { exact: true })).toBeVisible();
  await expect(field).toHaveValue('approved.toml');

  await field.clear();
  await save.click();
  await expect(page.getByText('No unsaved changes', { exact: true })).toBeVisible();
  expect(fixture.patches.map((patch) => patch.changes)).toEqual([
    { 'mirroring.peer_manifest': 'approved.toml' },
    { 'mirroring.peer_manifest': '' },
  ]);
  await expect(page.getByText('No restart pending', { exact: true })).toBeVisible();
});

test('production surface: only a successful preview settings save refreshes the preview catalog', async ({ page, context, baseURL }) => {
  const instance = await mockSignedInInstance(page);
  if (!baseURL) throw new Error('Preview server URL is required');
  await context.addCookies([{ name: 'sourcelab_csrf', value: 'example-csrf', url: baseURL }]);
  let requests = 0;
  await page.route('**/api/v1/preview-plugins', (route) => {
    requests++;
    return route.fulfill({ json: { plugins: [] } });
  });
  await page.goto('/admin/settings');
  const save = page.getByRole('button', { name: 'Save changes' });
  const saved = page.getByText('Configuration saved and applied.', { exact: true });
  await page.getByRole('textbox', { name: 'Instance name', exact: true }).fill('Another Forge');
  await save.click();
  await expect(saved).toBeVisible();
  expect(requests).toBe(0);

  await page.getByLabel('Find a setting').fill('Audio and video preview');
  const media = page.getByRole('checkbox', { name: 'Audio and video preview' });
  await media.check();
  const refreshed = page.waitForResponse('**/api/v1/preview-plugins');
  await save.click();
  await refreshed;
  await expect(saved).toBeVisible();
  expect(requests).toBe(1);

  instance.conflict();
  await media.uncheck();
  await save.click();
  await expect(page.getByRole('alert')).toHaveText('Configuration changed. Reload before saving.');
  expect(requests).toBe(1);
});

test('settings links restore the active section and keep edits when switching sections', async ({ page }) => {
  await mockSignedInInstance(page);
  await page.setViewportSize({ width: 1280, height: 900 });
  await page.goto('/admin/settings?section=authentication');
  await expect(page.getByRole('heading', { name: 'Authentication', exact: true })).toBeVisible();
  const registration = page.getByRole('checkbox', { name: 'Public registration' });
  await registration.check();
  const section = page.getByRole('button', { name: 'Authentication', exact: true });
  await section.click();
  await expect(section).toHaveAttribute('aria-expanded', 'false');
  await expect(registration).toHaveCount(0);
  await section.click();
  await expect(registration).toBeChecked();
  await openSection(page, 'Network and Lore', 'Server');
  await expect(page).toHaveURL(/section=server/);
  await expect(page.getByText('1 unsaved change', { exact: true })).toBeVisible();
  await page.goBack();
  await expect(page.getByRole('checkbox', { name: 'Public registration' })).toBeChecked();
  const search = page.getByRole('searchbox', { name: 'Find a setting' });
  await search.fill('registration account');
  await expect(page.getByRole('checkbox', { name: 'Public registration' })).toBeVisible();
  await expect(page.getByRole('textbox', { name: 'Public web URL' })).toHaveCount(0);
});

for (const width of [390, 1440]) {
  test(`production surface saves CI runner dispatch as a live policy at ${width}px`, async ({ page, context, baseURL }) => {
    const instance = await mockSignedInInstance(page);
    if (!baseURL) throw new Error('Preview server URL is required');
    await context.addCookies([{ name: 'sourcelab_csrf', value: 'example-csrf', url: baseURL }]);
    await page.setViewportSize({ width, height: 860 });
    await page.goto('/admin/settings');
    await openSection(page, 'CI/CD policies', 'Runner dispatch');
    const control = page.getByRole('checkbox', { name: 'Allow runners to claim new CI work' });
    await expect(control).toBeChecked();
    await control.uncheck();
    await page.getByRole('button', { name: 'Save changes' }).click();
    await expect(page.getByText('Configuration saved and applied.', { exact: true })).toBeVisible();
    expect(instance.patches.at(-1)?.changes).toEqual({ 'ci.runner_claims_enabled': false });
    await page.reload();
    await openSection(page, 'CI/CD policies', 'Runner dispatch');
    await expect(control).not.toBeChecked();
  });
}

for (const readOnly of [true, false]) {
  test(`explains ${readOnly ? 'read-only' : 'admin-only'} repository creation without requesting destinations`, async ({ page }) => {
    await mockSignedInInstance(page, readOnly);
    let destinationRequests = 0;
    let resolvePolicy: (() => void) | undefined;
    const policyReady = new Promise<void>((resolve) => { resolvePolicy = resolve; });
    await page.route('**/api/v1/instance', async (route) => {
      await policyReady;
      return route.fulfill({ json: {
        name: 'Northstar Forge',
        read_only: readOnly,
        allow_user_repository_creation: false,
        allow_public_registration: false,
        default_repository_visibility: 'private',
      } });
    });
    await page.route('**/api/v1/user/repository-destinations', (route) => {
      destinationRequests++;
      return route.fulfill({ status: 403, json: { error: 'Unexpected destination request' } });
    });

    await page.goto('/repositories/new', { waitUntil: 'domcontentloaded' });
    try {
      await expect(page.getByText('Loading…', { exact: true })).toBeVisible();
      await expect(page.getByLabel('Project *')).toHaveCount(0);
    } finally {
      resolvePolicy?.();
    }
    await expect(page.getByRole('status').filter({ hasText: readOnly
      ? 'This SourceLab instance is read-only. New repositories cannot be created.'
      : 'Only instance administrators can create repositories on this instance.' })).toBeVisible();
    await expect(page.getByLabel('Project *')).toHaveCount(0);
    expect(destinationRequests).toBe(0);
  });
}

for (const width of [360, 1280]) {
  test(`settings search finds the dedicated theme editor at ${width}px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    await mockSignedInInstance(page);
    await page.goto('/admin/settings');
    const search = page.getByRole('searchbox', { name: 'Find a setting' });
    const result = page.getByRole('region', { name: 'Theme catalog' });
    await expect(result).toHaveCount(0);

    await search.fill('instance.themes');
    await expect(result.getByRole('link', { name: 'Manage themes' })).toHaveAttribute('href', '/admin/appearance/themes');
    await expect(page.getByRole('textbox', { name: 'Theme catalog' })).toHaveCount(0);
    await expect(page.getByText('No settings found.', { exact: false })).toHaveCount(0);

    await search.fill('nothing matches this setting');
    await expect(result).toHaveCount(0);
    await expect(page.getByText('No settings found.', { exact: false })).toBeVisible();

    await search.fill('theme catalog');
    await result.getByRole('link', { name: 'Manage themes' }).click();
    await expect(page).toHaveURL(/\/admin\/appearance\/themes$/);
    await expect(page.getByRole('heading', { name: 'Theme library' })).toBeVisible();
  });
}
