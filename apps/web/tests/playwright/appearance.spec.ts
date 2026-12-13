import { expect, test } from './fixture';

const profile = {
  name: 'North Forge',
  default_repository_visibility: 'private',
  allow_public_registration: false,
  color_scheme: 'dark',
  motion: { level: 'disabled', override: false },
  themes: {
    default: 'forest',
    enabled: ['forest'],
    enforced: true,
    custom: [],
  },
};

test('anonymous entry modes honor instance branding, theme and registration', async ({
  page,
}) => {
  let landing = 'sign_in';
  await page.route('**/api/v1/instance', (route) =>
    route.fulfill({
      json: {
        ...profile,
        landing_mode: landing,
        landing_markdown: '# Northwind\n\nWelcome **aboard**.',
      },
    }),
  );
  await page.route('**/api/v1/search/repositories?*', (route) => {
    expect(new URL(route.request().url()).searchParams.get('scope')).toBe(
      'public',
    );
    return route.fulfill({ json: [] });
  });
  for (const [mode, heading] of [
    ['sign_in', 'Sign in to North Forge'],
    ['product_showcase', 'Code together. Own the forge.'],
    ['custom_markdown', 'Northwind'],
    ['explore_repositories', 'Public repositories'],
  ] as const) {
    landing = mode;
    await page.goto('/');
    await expect(page.getByRole('heading', { level: 1 })).toHaveText(heading);
    await expect(page.locator('a[href="/register"]')).toHaveCount(0);
    await expect(
      page.getByRole('button', { name: /appearance|theme/i }),
    ).toHaveCount(0);
    await expect(page.locator('html')).toHaveAttribute(
      'data-motion',
      'disabled',
    );
    await expect(page.locator('body')).toHaveCSS(
      'background-color',
      'rgb(15, 26, 21)',
    );
    await expect(page.locator('header button').first()).toHaveCSS(
      'transition-duration',
      '0s',
    );
  }
  await expect(
    page.getByText('No public repositories available.'),
  ).toBeVisible();
});

test('instance enforcement supersedes an existing personal appearance', async ({
  page,
}) => {
  await page.route('**/api/v1/instance', (route) =>
    route.fulfill({ json: profile }),
  );
  await page.route('**/api/v1/auth/me', (route) =>
    route.fulfill({
      json: {
        user: {
          username: 'river',
          id: '00000000-0000-4000-8000-000000000012',
          email: 'river@example.test',
          appearance: { theme: 'dracula', scheme: 'light', motion: 'full' },
        },
      },
    }),
  );
  await page.goto('/');
  await expect(page).toHaveURL(/\/dashboard$/);
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark');
  await expect(page.locator('html')).toHaveAttribute('data-motion', 'disabled');
  await expect(page.locator('body')).toHaveCSS(
    'background-color',
    'rgb(15, 26, 21)',
  );
});

test('reduced system preference suppresses transitions', async ({ page }) => {
  await page.emulateMedia({ reducedMotion: 'reduce' });
  await page.goto('/');
  await expect(page.locator('.actions a').first()).toHaveCSS(
    'transition-duration',
    '0s',
  );
});

test('theme library stages safe changes and publishes only on save', async ({
  page,
}) => {
  await page.route('**/api/v1/auth/me', (route) =>
    route.fulfill({
      json: {
        user: {
          username: 'operator',
          id: '00000000-0000-4000-8000-000000000012',
          email: 'studio@example.test',
          is_admin: true,
        },
      },
    }),
  );
  const initial = JSON.stringify({
    default: 'sourcelab',
    enabled: ['sourcelab', 'forest'],
    custom: [],
    enforced: false,
  });
  let catalog = initial;
  await page.route('**/api/v1/admin/configuration', (route) => {
    if (route.request().method() === 'PATCH')
      catalog = route.request().postDataJSON().changes['instance.themes'];
    return route.fulfill({
      json: {
        revision: 'test',
        settings: [
          {
            key: 'instance.themes',
            section: 'instance',
            label: 'Theme catalog',
            description: 'Themes',
            type: 'string',
            value: catalog,
            source: 'toml',
            editable: true,
            sensitive: false,
            restart_required: false,
            restart_pending: false,
          },
        ],
      },
    });
  });
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto('/admin/appearance/themes');
  const button = (name: string) =>
    page.getByRole('button', { name, exact: true });
  await expect(button('Delete')).toHaveCount(0);
  await button('Duplicate').click();
  await page.getByLabel('Theme name').fill('Orchard');
  await page.getByLabel('light canvas').fill('#abc123');
  await expect(page.locator('.previews section').first()).toHaveCSS(
    'background-color',
    'rgb(171, 193, 35)',
  );
  expect(catalog).toBe(initial);
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(
    390,
  );
  const download = page.waitForEvent('download');
  await button('Export').click();
  const file = await download;
  expect(file.suggestedFilename()).toBe('Orchard.json');
  await button('Save changes').click();
  await expect(
    page.getByRole('status').filter({ hasText: 'Appearance saved.' }),
  ).toBeVisible();
  expect(catalog).toContain('Orchard');
  await page.reload();
  await button('Orchard').click();
  page.once('dialog', (dialog) => dialog.accept());
  await button('Delete').click();
  await expect(button('Orchard')).toHaveCount(0);
  const uploader = page.locator('input[type=file]');
  await uploader.setInputFiles({
    name: 'invalid.json',
    mimeType: 'application/json',
    buffer: Buffer.from('{"css":"body{}"}'),
  });
  await expect(page.getByRole('alert')).toContainText('valid SourceLab theme');
  await expect(uploader).toBeHidden();
  const chooser = page.waitForEvent('filechooser');
  await button('Import JSON').press('Enter');
  await (await chooser).setFiles(await file.path());
  await expect(button('Orchard')).toBeVisible();
  await page.getByLabel('Enable Forest').uncheck();
  await page.getByLabel('Enforce theme and color scheme').check();
  await button('Save changes').click();
  await expect(
    page.getByRole('status').filter({ hasText: 'Appearance saved.' }),
  ).toBeVisible();
  expect(catalog).toContain('"enforced":true');
  expect(catalog).not.toContain('"forest"');
});
