import { expect, type Locator, test } from './fixture';
import { themeToken } from './theme-token';

const repoId = '00000000-0000-4000-8000-000000000040';
const userId = '00000000-0000-4000-8000-000000000042';
const path = '/river/renderer';
const png = Buffer.from(
  'iVBORw0KGgoAAAANSUhEUgAAAAIAAAACCAYAAABytg0kAAAAEElEQVR4nGNg6DjzH4xhDABNPAlNgB7YMgAAAABJRU5ErkJggg==',
  'base64',
);
const hash = 'a'.repeat(64);
const iconPath = `/api/v1/repos/${repoId}/icon`;
const repo = {
  id: repoId,
  project_id: '00000000-0000-4000-8000-000000000041',
  owner: 'river',
  slug: 'renderer',
  description: 'Layout fixture',
  website: 'https://source.example.test',
  topics: ['renderer', 'graphics'],
  visibility: 'private',
  archived: false,
  issues_enabled: true,
  pulls_enabled: true,
  provisioning_state: 'active',
  lore_remote_name: 'river/renderer',
  lore_remote_url: null,
  created_at: '2026-12-01T00:00:00Z',
};

test('production surface sets and clears the icon in repository General settings', async ({
  page,
  context,
  baseURL,
}) => {
  if (!baseURL) throw Error('Preview URL is required');
  await page.setViewportSize({ width: 390, height: 844 });
  await context.addCookies([
    { name: 'sourcelab_csrf', value: 'test-csrf', url: baseURL },
  ]);
  let iconVersion: string | undefined;
  await page.route('**/api/v1/auth/me', (route) =>
    route.fulfill({
      json: {
        user: {
          id: userId,
          username: 'river',
          email: 'river@example.test',
        },
      },
    }),
  );
  await page.route('**/api/v1/instance', (route) =>
    route.fulfill({
      json: {
        name: 'SourceLab',
        allow_public_registration: true,
        default_repository_visibility: 'private',
        color_scheme: 'system',
        themes: { default: 'sourcelab', enabled: ['sourcelab'], enforced: true, custom: [] },
      },
    }),
  );
  await page.route(`**/api/v1/repos/by-path${path}`, (route) =>
    route.fulfill({ json: { ...repo, icon_version: iconVersion } }),
  );
  await page.route(`**/api/v1/repos/${repoId}/settings*`, (route) =>
    route.fulfill({
      json: {
        repository: { ...repo, icon_version: iconVersion },
        owner: { id: userId, username: 'river' },
        collaborators: [],
        storage: {
          storage_bytes: 0,
          revision_count: 0,
          latest_revision: '',
          stats_available: false,
        },
        default_branch_supported: false,
      },
    }),
  );
  await page.route(`**/api/v1/repos/${repoId}/permissions`, (route) =>
    route.fulfill({
      json: {
        can_view: true,
        can_write: true,
        can_admin: true,
        can_create_issue: true,
        archived: false,
        issues_enabled: true,
        pulls_enabled: true,
      },
    }),
  );
  await page.route(`**/api/v1/repos/${repoId}/open-counts`, (route) =>
    route.fulfill({
      json: {
        open_issues: 0,
        open_pull_requests: 0,
      },
    }),
  );
  await page.route(`**/api/v1/repos/${repoId}/branch-catalog*`, (route) =>
    route.fulfill({
      json: {
        branches: [],
        default_id: '',
        can_publish: false,
      },
    }),
  );
  await page.route(`**/api/v1/repos/${repoId}/history*`, (route) =>
    route.fulfill({ json: { entries: [], has_more: false, total: 0 } }),
  );
  await page.route(`**/api/v1/repos/${repoId}/readme*`, (route) =>
    route.fulfill({ status: 404, json: { error: 'No README' } }),
  );
  await page.route(`**/api/v1/repos/${repoId}/tree*`, (route) =>
    route.fulfill({ json: { entries: [], revision: 'aaaa' } }),
  );
  await page.route(`**/api/v1/repos/${repoId}/branches`, (route) =>
    route.fulfill({ json: { branches: [] } }),
  );
  await page.route(`**/api/v1/repos/${repoId}/star`, (route) =>
    route.fulfill({ json: { starred: false, count: 0 } }),
  );
  await page.route(`**/api/v1/repos/${repoId}/releases?limit=1`, (route) =>
    route.fulfill({
      json: { releases: [], total: 0, can_publish: false, can_edit: false },
    }),
  );
  await page.route('**/api/v1/user/work/recent', (route) =>
    route.fulfill({ status: 204 }),
  );
  await page.route(`**${iconPath}`, (route) => {
    expect(route.request().headers()['x-csrf-token']).toBe('test-csrf');
    if (route.request().method() === 'PUT') {
      expect(route.request().postDataJSON()).toEqual({
        icon: `data:image/png;base64,${png.toString('base64')}`,
      });
      iconVersion = hash;
    } else {
      expect(route.request().method()).toBe('DELETE');
      iconVersion = undefined;
    }
    return route.fulfill({ json: { icon_version: iconVersion ?? '' } });
  });
  await page.route(`**${iconPath}?v=${hash}`, (route) =>
    route.fulfill({ body: png, contentType: 'image/png' }),
  );

  await page.goto(`${path}/settings`);
  const section = page.getByRole('region', { name: 'Repository icon' });
  const settingsIcon = section.locator('.avatar');

  async function expectIconSurfaces(...icons: Locator[]) {
    // The initial document carries fallback CSS. Read the neutral token
    // only after the application has applied its configured palette.
    await expect(page.locator('html')).toHaveAttribute('data-theme', 'system');
    for (const colorScheme of ['light', 'dark'] as const) {
      await page.emulateMedia({ colorScheme });
      const background = await themeToken(page, 'background-color', '--color-surface-3');
      for (const icon of icons) {
        await expect(icon).toBeVisible();
        await expect(icon).toHaveCSS('background-color', background);
      }
    }
  }

  const upload = section.getByRole('button', {
    name: 'Choose repository icon',
  });
  await expect(section.getByText('Using repository initials')).toBeVisible();
  const invalidChooser = page.waitForEvent('filechooser');
  await upload.click();
  await (await invalidChooser).setFiles({
    name: 'icon.svg',
    mimeType: 'image/svg+xml',
    buffer: Buffer.from('<svg/>'),
  });
  await expect(section.getByRole('alert')).toContainText(
    'SVG and other formats are not supported',
  );
  const filename = `${'renderer'.repeat(16)}.png`;
  const validChooser = page.waitForEvent('filechooser');
  await upload.click();
  await (await validChooser).setFiles({
    name: filename,
    mimeType: 'image/png',
    buffer: png,
  });
  await expect(section.getByText(`Selected ${filename}.`, { exact: true })).toBeVisible();
  const save = section.getByRole('button', { name: 'Save icon' });
  for (const width of [320, 390]) {
    await page.setViewportSize({ width, height: 844 });
    await expectIconSurfaces(settingsIcon);
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
    await expect(save).toBeEnabled();
  }
  await save.click();
  await expect(section.getByRole('status')).toHaveText(
    'Repository icon saved.',
  );
  await expect(section.locator('img')).toHaveAttribute(
    'src',
    `${iconPath}?v=${hash}`,
  );
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(
    390,
  );

  await expect(page.getByRole('textbox', { name: 'Website' })).toHaveValue(
    repo.website,
  );
  await expect(page.getByRole('textbox', { name: 'Topics' })).toHaveValue(
    'renderer, graphics',
  );
  await page.reload();
  await expect(section.locator('img')).toBeVisible();
  await page.setViewportSize({ width: 1440, height: 900 });
  const sidebar = page.getByRole('complementary', { name: 'Project' });
  await expect(sidebar.locator('img')).toBeVisible();
  await sidebar.getByRole('link', { name: 'renderer', exact: true }).click();
  await expect(page.locator('.project-avatar img')).toHaveAttribute(
    'src',
    `${iconPath}?v=${hash}`,
  );

  const sidebarIcon = sidebar.locator('.stamp');
  await expectIconSurfaces(sidebarIcon, page.locator('.project-avatar'));

  await expect(
    page.getByRole('link', { name: 'source.example.test' }),
  ).toHaveAttribute('href', repo.website + '/');
  await expect(page.locator('ul[aria-label=Topics]')).toContainText('graphics');

  await page.goto(`${path}/settings`);
  await expectIconSurfaces(sidebarIcon, settingsIcon);
  await section
    .getByRole('button', { name: 'Use repository initials' })
    .click();
  await expect(section.getByRole('status')).toHaveText(
    'Repository icon removed.',
  );
  await expect(section.locator('img')).toHaveCount(0);
  await expect(sidebar.locator('img')).toHaveCount(0);
  expect(iconVersion).toBeUndefined();
});
