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

for (const width of [320, 390, 1440]) {
  test(`production surface: guest theme is usable and remembered at ${width}px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 850 });
    await page.emulateMedia({ colorScheme: 'light' });
    const name = 'Northwind Game Development Studio';
    await page.route('**/api/v1/instance', (route) => route.fulfill({ json: {
      ...profile, name, landing_mode: 'product_showcase', themes: { ...profile.themes, enforced: false },
    } }));
    const picker = page.locator('header').getByRole('combobox', { name: 'Theme', exact: true });
    const brand = page.getByRole('link', { name: `${name} home` });
    const root = page.locator('html');
    const body = page.locator('body');
    await page.goto('/sign-in');
    // The visitor policy comes from the same response as the instance brand.
    await expect(brand).toBeVisible({ timeout: 30_000 });
    await expect(picker).toBeInViewport();
    await expect(picker).toHaveValue('');
    await expect(root).toHaveAttribute('data-theme', 'dark');
    await picker.press('Home');
    await picker.press('l');
    await expect(picker).toHaveValue('light');
    await expect(picker.locator('..')).toHaveCSS('outline-style', 'solid');
    await expect(body).toHaveCSS('background-color', 'rgb(244, 246, 238)');
    await picker.selectOption('dark');
    await expect(body).toHaveCSS('background-color', 'rgb(15, 26, 21)');
    await brand.click();
    await expect(page.getByRole('heading', { level: 1 })).toHaveText('Code together. Own the forge.');
    await expect(picker).toHaveValue('dark');
    await page.reload();
    await expect(picker).toHaveValue('dark');
    await expect(body).toHaveCSS('background-color', 'rgb(15, 26, 21)');
    await picker.selectOption('system');
    await expect(body).toHaveCSS('background-color', 'rgb(244, 246, 238)');
    await page.emulateMedia({ colorScheme: 'dark' });
    await expect(body).toHaveCSS('background-color', 'rgb(15, 26, 21)');
    await picker.selectOption('');
    await expect(root).toHaveAttribute('data-theme', 'dark');
    await expect.poll(() => root.evaluate((el) => el.scrollWidth <= el.clientWidth)).toBe(true);
  });
}

test('production surface: saved guest scheme never overrides instance enforcement or account settings', async ({ page }) => {
  let enforced = false;
  let signedIn = false;
  const picker = page.locator('header').getByRole('combobox', { name: 'Theme', exact: true });
  await page.route('**/api/v1/instance', (route) => route.fulfill({ json: {
    ...profile, themes: { ...profile.themes, enforced },
  } }));
  await page.route('**/api/v1/auth/me', (route) => signedIn ? route.fulfill({ json: { user: {
    id: '00000000-0000-4000-8000-000000000012', username: 'river', email: 'river@example.test',
    appearance: { theme: '', scheme: 'dark', motion: '' },
  } } }) : route.fulfill({ status: 401, json: { error: 'Unauthorized' } }));
  const appearanceWrites: string[] = [];
  page.on('request', (r) => { if (new URL(r.url()).pathname.endsWith('/user/appearance')) appearanceWrites.push(r.method()); });
  await page.goto('/sign-in');
  await picker.selectOption('light');
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'light');
  enforced = true;
  await page.reload();
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('Sign in to North Forge');
  await expect(picker).toHaveCount(0);
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark');
  enforced = false;
  signedIn = true;
  await page.goto('/@me/preferences');
  await expect(page.getByLabel('Color scheme')).toHaveValue('dark');
  await expect(picker).toHaveCount(0);
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark');
  signedIn = false;
  await page.goto('/sign-in');
  await expect(picker).toHaveValue('light');
  expect(appearanceWrites).toEqual([]);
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

for (const [width, status] of [[320, 503], [1440, 200]] as const) {
  test(`appearance save retains focus and prevents lost edits at ${width}px`, async ({ page }, info) => {
    test.skip(info.project.name !== 'preview', 'Exercises controlled request timing in the compiled app.');
    await page.setViewportSize({ width, height: 830 });
    const user = {
      id: '00000000-0000-4000-8000-000000000012',
      username: 'river',
      email: 'river@example.test',
      appearance: { theme: '', scheme: '', motion: '' },
    };
    const selected = { theme: 'forest', scheme: 'light', motion: 'reduced' };
    await page.route('**/api/v1/auth/me', (route) => route.fulfill({ json: { user } }));
    const hold = Promise.withResolvers<void>();
    const requests: unknown[] = [];
    await page.route('**/api/v1/user/appearance', async (route) => {
      expect(route.request().method()).toBe('PUT');
      requests.push(route.request().postDataJSON());
      if (requests.length === 1) {
        await hold.promise;
        if (status !== 200) {
          await route.fulfill({ status, json: { error: 'Appearance settings are temporarily unavailable.' } });
          return;
        }
      }
      user.appearance = selected;
      await route.fulfill({ json: user.appearance });
    });

    await page.goto('/@me/preferences');
    const appearance = page.getByRole('region', { name: 'Appearance' });
    const buttons = appearance.getByRole('button', { name: /sav(?:e|ing) appearance/i });
    const theme = appearance.getByLabel('Theme', { exact: true });
    const scheme = appearance.getByLabel('Color scheme');
    const motion = appearance.getByLabel('Animations');
    const save = appearance.getByRole('button', { name: 'Save appearance' });
    await theme.selectOption(selected.theme);
    await scheme.selectOption(selected.scheme);
    await motion.selectOption(selected.motion);
    try {
      await save.press('Enter');
      await expect.poll(() => requests).toEqual([selected]);
      await expect(buttons).toBeFocused();
      await expect(buttons).toHaveAccessibleName('Saving appearance…');
      await expect(buttons).toHaveAttribute('aria-disabled', 'true');
      await expect(theme).toBeDisabled();
      await expect(scheme).toBeDisabled();
      await expect(motion).toBeDisabled();
      await page.keyboard.press('Space');
      await page.keyboard.press('Enter');
      expect(requests).toEqual([selected]);
    } finally {
      hold.resolve();
    }

    if (status !== 200) {
      const alert = appearance.getByRole('alert');
      await expect(alert).toHaveText('Appearance settings are temporarily unavailable.');
      await expect(save).toBeFocused();
      await expect(save).toBeEnabled();
      await expect(theme).toHaveValue(selected.theme);
      await expect(scheme).toHaveValue(selected.scheme);
      await expect(motion).toHaveValue(selected.motion);
      await page.keyboard.press('Enter');
      await expect(alert).toHaveCount(0);
    }
    await expect(appearance.getByRole('status')).toHaveText('Appearance saved for your account.');
    await expect(save).toBeFocused();
    await expect(theme).toBeEnabled();
    await expect(scheme).toBeEnabled();
    await expect(motion).toBeEnabled();
    expect(requests).toEqual(status === 200 ? [selected] : [selected, selected]);
    await expect(page.locator('html')).toHaveAttribute('data-theme', 'light');
    await expect(page.locator('html')).toHaveAttribute('data-motion', 'reduced');
    await page.reload();
    await expect(theme).toHaveValue(selected.theme);
    await expect(scheme).toHaveValue(selected.scheme);
    await expect(motion).toHaveValue(selected.motion);
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
  });
}
