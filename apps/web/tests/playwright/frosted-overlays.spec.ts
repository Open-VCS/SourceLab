import { expect, type Locator, type Page, test } from './fixture';

const repository = {
  id: '00000000-0000-4000-8000-000000000042',
  project_id: '00000000-0000-4000-8000-000000000043',
  owner: 'river',
  slug: 'sourcelab',
  description:
    'Work on SourceLab, browse the code, and review changes in Lore.',
  archived: false,
  issues_enabled: true,
  pulls_enabled: true,
  lore_remote_url: 'lore://forge.example.test:41337/sourcelab',
  visibility: 'public',
  provisioning_state: 'active',
  lore_remote_name: 'sourcelab',
  created_at: '2026-07-23T00:00:00Z',
};

async function useWorkspace(page: Page): Promise<void> {
  await page.route('**/api/v1/auth/me', (route) =>
    route.fulfill({
      json: {
        user: {
          id: '00000000-0000-4000-8000-000000000001',
          username: 'river',
          email: 'river@source.example.test',
          is_admin: true,
        },
      },
    }),
  );
  await page.route('**/api/v1/user/repos', (route) =>
    route.fulfill({ json: [repository] }),
  );
  await page.route('**/api/v1/instance', (route) =>
    route.fulfill({
      json: {
        name: 'SourceLab',
        allow_public_registration: true,
        default_repository_visibility: 'private',
      },
    }),
  );
  await page.route('**/api/v1/user/work/todos?*', (route) =>
    route.fulfill({ json: { items: [], next_offset: null, total: 0 } }),
  );
  await page.route('**/api/v1/user/work/items?*', (route) =>
    route.fulfill({ json: { items: [], next_offset: null, counts: {} } }),
  );
  await page.route('**/api/v1/user/work/activity?*', (route) =>
    route.fulfill({ json: { items: [], next_offset: null } }),
  );
  await page.route('**/api/v1/user/work/access?*', (route) =>
    route.fulfill({
      json: {
        items: [
          {
            id: repository.id,
            repository_id: repository.id,
            kind: 'repository',
            title: 'river/sourcelab',
            repository: 'river/sourcelab',
            occurred_at: repository.created_at,
            href: '/river/sourcelab',
            starred: false,
          },
        ],
        next_offset: null,
      },
    }),
  );
  await page.route('**/api/v1/repos/by-path/river/sourcelab', (route) =>
    route.fulfill({ json: repository }),
  );
  await page.route(`**/api/v1/repos/${repository.id}/history**`, (route) =>
    route.fulfill({
      json: {
        entries: [
          {
            revision: 'abcdef0123456789',
            summary: 'Document the Lore workflow',
          },
        ],
        has_more: false,
        total: 1,
      },
    }),
  );
  await page.route(`**/api/v1/repos/${repository.id}/readme`, (route) =>
    route.fulfill({
      json: {
        path: 'README.md',
        content: '# SourceLab\nA native collaboration tool for Lore.',
      },
    }),
  );
  await page.route(`**/api/v1/repos/${repository.id}/permissions`, (route) =>
    route.fulfill({ status: 403, json: {} }),
  );
  await page.route(`**/api/v1/repos/${repository.id}/settings?include_storage=false`, (route) =>
    route.fulfill({
      json: {
        repository,
        owner: {
          id: '00000000-0000-4000-8000-000000000001',
          username: 'river',
        },
        collaborators: [],
        storage: {
          storage_bytes: 4096,
          latest_revision: 'abcdef0123456789',
          revision_count: 1,
          stats_available: true,
        },
        default_branch_supported: false,
      },
    }),
  );
  await page.route(`**/api/v1/repos/${repository.id}/labels**`, (route) =>
    route.fulfill({ json: [] }),
  );
  await page.route(`**/api/v1/repos/${repository.id}/milestones**`, (route) =>
    route.fulfill({ json: [] }),
  );
  await page.route(`**/api/v1/repos/${repository.id}/tree**`, (route) =>
    route.fulfill({
      json: {
        entries: [
          { path: 'README.md', kind: 'file' },
          { path: 'src', kind: 'dir' },
        ],
        revision: 'abcdef0123456789',
      },
    }),
  );
}

async function expectInsideViewport(page: Page, panel: Locator): Promise<void> {
  const bounds = await panel.boundingBox();
  if (!bounds) throw new Error('Overlay is not rendered');
  const { width, height, scrollWidth } = await page.evaluate(() => ({
    width: document.documentElement.clientWidth,
    height: window.innerHeight,
    scrollWidth: document.documentElement.scrollWidth,
  }));
  expect(scrollWidth).toBe(width);
  expect(bounds.x).toBeGreaterThanOrEqual(0);
  expect(bounds.x + bounds.width).toBeLessThanOrEqual(width + 1);
  expect(bounds.y).toBeGreaterThanOrEqual(0);
  expect(bounds.y + bounds.height).toBeLessThanOrEqual(height + 1);
}

async function openAccountMenu(page: Page): Promise<Locator> {
  await useWorkspace(page);
  await page.clock.setFixedTime(new Date('2026-12-07T10:00:00Z'));
  await page.goto('/dashboard');
  await expect(
    page.getByRole('heading', { level: 1, name: /river/ }),
  ).toBeVisible();
  await expect(
    page
      .locator('main')
      .getByRole('link', { name: /sourcelab/i })
      .first(),
  ).toBeVisible();
  await page.getByRole('button', { name: 'Account menu for river' }).click();
  const menu = page.getByRole('menu', { name: 'Account menu for river' });
  await expect(
    menu.getByRole('menuitem', { name: 'Settings', exact: true }),
  ).toBeVisible();
  return menu;
}

for (const colorScheme of ['dark', 'light'] as const) {
  for (const width of [320, 360, 1280]) {
    test.describe(`${colorScheme} at ${width}px`, () => {
      test.use({
        viewport: { width, height: width < 640 ? 780 : 840 },
        colorScheme,
        hasTouch: width < 640,
      });

      test('production surface contains the account and navigation overlays without horizontal scrolling', async ({
        page,
      }) => {
        const menu = await openAccountMenu(page);
        await expectInsideViewport(page, menu);
        const captureDir = process.env.SOURCELAB_GLASS_CAPTURE;
        if (captureDir && width !== 320) {
          await page.screenshot({
            path: `${captureDir}/account-${colorScheme}-${width}.png`,
            animations: 'disabled',
          });
        }
        await page.keyboard.press('Escape');
        await expect(menu).toBeHidden();
        await expect(
          page.getByRole('button', { name: 'Account menu for river' }),
        ).toBeFocused();

        await page.getByRole('button', { name: 'Create', exact: true }).click();
        const create = page.getByRole('menu', { name: 'Create' });
        await expect(
          create.getByRole('menuitem', { name: 'New repository' }),
        ).toBeVisible();
        await expectInsideViewport(page, create);

        if (width < 640) {
          await page.getByRole('button', { name: 'Open menu' }).click();
          const navigation = page.getByRole('navigation', {
            name: 'Primary navigation',
          });
          await expectInsideViewport(page, navigation);
          await expect(create).toBeHidden();
        }
      });
    });
  }

  test(`production surface renders real backdrop filtering on the ${colorScheme} dashboard`, async ({
    page,
  }) => {
    await page.setViewportSize({ width: 1280, height: 840 });
    await page.emulateMedia({ colorScheme });
    const menu = await openAccountMenu(page);
    const capture = async () =>
      (await menu.screenshot({ animations: 'disabled' })).toString('base64');
    const frosted = await capture();
    const noBlur = await page.addStyleTag({
      content:
        '#user-menu { backdrop-filter: none !important; -webkit-backdrop-filter: none !important; }',
    });
    const translucentUnblurred = await capture();
    await noBlur.evaluate((style) => style.parentNode?.removeChild(style));
    const noTransmission = await page.addStyleTag({
      content: '#user-menu { background: var(--color-surface-3) !important; }',
    });
    const opaque = await capture();
    await noTransmission.evaluate((style) =>
      style.parentNode?.removeChild(style),
    );

    // Compare rendered pixels on the real dashboard, not CSS declarations.
    // Ignore the border and shadow: only the interior can prove compositing.
    const difference = await page.evaluate(
      async (captures) => {
        async function pixels(encoded: string): Promise<ImageData> {
          const image = new Image();
          image.src = `data:image/png;base64,${encoded}`;
          await image.decode();
          const canvas = document.createElement('canvas');
          canvas.width = image.width;
          canvas.height = image.height;
          const context = canvas.getContext('2d');
          if (!context) throw new Error('Cannot inspect screenshot pixels');
          context.drawImage(image, 0, 0);
          return context.getImageData(
            16,
            16,
            image.width - 32,
            image.height - 32,
          );
        }
        const [normal, unfiltered, solid] = await Promise.all(
          captures.map(pixels),
        );
        if (!normal || !unfiltered || !solid)
          throw new Error('Missing screenshot');
        function changed(reference: ImageData, other: ImageData): number {
          let count = 0;
          for (let i = 0; i < reference.data.length; i += 4) {
            const max = Math.max(
              ...[0, 1, 2].map((channel) =>
                Math.abs(
                  (reference.data[i + channel] ?? 0) -
                    (other.data[i + channel] ?? 0),
                ),
              ),
            );
            if (max > 12) count++;
          }
          return count;
        }
        return {
          blur: changed(normal, unfiltered),
          translucency: changed(normal, solid),
        };
      },
      [frosted, translucentUnblurred, opaque],
    );
    expect(difference.blur).toBeGreaterThan(200);
    expect(difference.translucency).toBeGreaterThan(200);
  });
}

test('production surface contains the clone popover and settings dialog at 360px', async ({
  page,
}) => {
  await page.setViewportSize({ width: 360, height: 780 });
  await useWorkspace(page);
  await page.goto('/river/sourcelab');
  await page.getByRole('button', { name: 'Code', exact: true }).click();
  const clone = page.getByRole('region', { name: 'Clone with Lore' });
  await expect(
    clone.getByRole('button', { name: 'Copy to clipboard' }),
  ).toBeVisible();
  await expectInsideViewport(page, clone);

  await page.goto('/river/sourcelab/settings/repository');
  await expect(page.getByRole('heading', { name: 'Repository settings' })).toBeVisible();
  await page.getByRole('button', { name: 'Archive', exact: true }).click();
  const dialog = page.getByRole('dialog', { name: 'Archive repository?' });
  await expect(dialog.getByRole('button', { name: 'Cancel' })).toBeVisible();
  await expectInsideViewport(page, dialog);
  await dialog.getByRole('heading', { name: 'Archive repository?' }).click();
  await expect(dialog).toBeVisible();
  await page.mouse.click(1, 1);
  await expect(dialog).toBeHidden();
  await page.getByRole('button', { name: 'Archive', exact: true }).click();
  await dialog.getByRole('button', { name: 'Cancel' }).click();
  await expect(dialog).toBeHidden();
  await expect.poll(() => page.evaluate(() => document.documentElement.scrollWidth)).toBe(360);
});

test('production surface avoids scrolling the clone menu when it fits', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 360 });
  await useWorkspace(page);
  await page.goto('/river/sourcelab');
  const trigger = page.getByRole('button', { name: 'Code', exact: true });
  await expect(trigger).toBeVisible();
  await page.addStyleTag({ content: 'body { min-height: 160vh; }' });
  await trigger.evaluate((button) => window.scrollBy(0, button.getBoundingClientRect().top - 64));
  await trigger.click();
  const clone = page.getByRole('region', { name: 'Clone with Lore' });
  await expectInsideViewport(page, clone);
  await expect.poll(() => clone.evaluate((panel) => panel.scrollHeight - panel.clientHeight)).toBe(0);
  const preferences = clone.getByRole('link', { name: 'Preferences' });
  await expect(preferences).toBeInViewport();

  await page.setViewportSize({ width: 1280, height: 270 });
  await expect.poll(() => clone.evaluate((panel) => panel.scrollHeight - panel.clientHeight)).toBeGreaterThan(0);
  await expectInsideViewport(page, clone);
  await preferences.focus();
  await expect(preferences).toBeInViewport();
  expect(await clone.evaluate((panel) => panel.scrollTop)).toBeGreaterThan(0);
});

test('production surface scrolls keyboard focus within a short account menu', async ({
  page,
}) => {
  await page.setViewportSize({ width: 320, height: 260 });
  const menu = await openAccountMenu(page);
  await expectInsideViewport(page, menu);
  await page.keyboard.press('End');
  const lastItem = menu.getByRole('menuitem', { name: 'Log out' });
  await expect(lastItem).toBeFocused();
  await expect(lastItem).toBeInViewport();
  expect(await menu.evaluate((panel) => panel.scrollTop)).toBeGreaterThan(0);
});

for (const theme of ['light', 'dark'] as const) {
  test(`clone disclosure fits a 320px viewport and keeps keyboard and pointer actions usable in ${theme}`, async ({
    page,
  }) => {
    await page.setViewportSize({ width: 320, height: 780 });
    await page.emulateMedia({ colorScheme: theme });
    await useWorkspace(page);
    await page.goto('/river/sourcelab');

    const trigger = page.getByRole('button', { name: 'Code', exact: true });
    await trigger.focus();
    await page.keyboard.press('Enter');
    const clone = page.getByRole('region', { name: 'Clone with Lore' });
    const native = clone.getByRole('tab', { name: 'Lore URL' });
    const cli = clone.getByRole('tab', { name: 'Lore CLI' });

    await expectInsideViewport(page, clone);
    await expectInsideViewport(page, native);
    await expectInsideViewport(page, cli);
    await expect.poll(() => page.evaluate(() => document.documentElement.scrollWidth)).toBe(320);

    await page.keyboard.press('Tab');
    await expect(native).toBeFocused();
    await page.keyboard.press('ArrowRight');
    await expect(cli).toBeFocused();
    await expect(cli).toHaveAttribute('aria-selected', 'true');
    await expect(clone.getByRole('textbox', { name: 'Lore CLI command' })).toHaveValue(
      `lore clone ${repository.lore_remote_url}`,
    );
    await page.keyboard.press('Escape');
    await expect(clone).toBeHidden();
    await expect(trigger).toBeFocused();

    await trigger.click();
    await native.click();
    await expect(clone.getByRole('textbox', { name: 'Lore URL' })).toHaveValue(
      repository.lore_remote_url,
    );
    await page.mouse.click(1, 1);
    await expect(clone).toBeHidden();

    await trigger.click();
    await clone.getByRole('link', { name: 'Preferences' }).click();
    await expect(page).toHaveURL(/\/@me\/preferences$/);
  });
}

for (const [width, theme] of [[320, 'dark'], [390, 'light'], [1440, 'dark']] as const) {
  test(`blocked clone clipboard access offers manual copy at ${width}px in ${theme}`, async ({ page }) => {
    await page.setViewportSize({ width, height: 780 });
    await page.emulateMedia({ colorScheme: theme });
    await page.addInitScript(({ unavailable }) => {
      Object.defineProperty(navigator, 'clipboard', {
        configurable: true,
        value: unavailable ? undefined : {
          writeText: () => Promise.reject(new DOMException('Clipboard permission denied', 'NotAllowedError')),
        },
      });
    }, { unavailable: width === 390 });
    await useWorkspace(page);
    await page.goto('/river/sourcelab');

    const trigger = page.getByRole('button', { name: 'Code', exact: true });
    await trigger.press('Enter');
    const clone = page.getByRole('region', { name: 'Clone with Lore' });
    await clone.getByRole('tab', { name: 'Lore URL' }).press('End');
    const command = clone.getByRole('textbox', { name: 'Lore CLI command' });
    await clone.getByRole('button', { name: 'Copy to clipboard' }).press('Enter');

    await expect(clone.getByRole('alert')).toContainText('Copy the text manually.');
    await expect(command).toBeFocused();
    await expect(command).toHaveValue(`lore clone ${repository.lore_remote_url}`);
    expect(await command.evaluate((element: HTMLInputElement) => [element.selectionStart, element.selectionEnd]))
      .toEqual([0, `lore clone ${repository.lore_remote_url}`.length]);
    await expectInsideViewport(page, clone);

    await clone.getByRole('tab', { name: 'Lore CLI' }).press('Home');
    await expect(clone.getByRole('alert')).toHaveCount(0);
    await expect(clone.getByRole('textbox', { name: 'Lore URL' })).toHaveValue(repository.lore_remote_url);
    await page.keyboard.press('Escape');
    await expect(clone).toBeHidden();
    await expect(trigger).toBeFocused();
  });
}

test('only the open clone method reports copy feedback when a request settles late', async ({ page }) => {
  await page.addInitScript(() => {
    let completeCopy: (allowed: boolean) => void = () => {};
    const writes: string[] = [];
    Object.assign(window, { completeCloneCopy: (allowed: boolean) => completeCopy(allowed), cloneCopyWrites: writes });
    Object.defineProperty(navigator, 'clipboard', {
      configurable: true,
      value: {
        writeText: (value: string) => {
          writes.push(value);
          return new Promise<void>((resolve, reject) => {
            completeCopy = (allowed) => {
              if (allowed) resolve();
              else reject(new DOMException('Clipboard permission denied', 'NotAllowedError'));
            };
          });
        },
      },
    });
  });
  await useWorkspace(page);
  await page.goto('/river/sourcelab');

  const trigger = page.getByRole('button', { name: 'Code', exact: true });
  await trigger.click();
  const clone = page.getByRole('region', { name: 'Clone with Lore' });
  const copy = clone.getByRole('button', { name: 'Copy to clipboard' });
  await copy.click();
  await clone.getByRole('tab', { name: 'Lore URL' }).press('End');
  const finishCopy = (allowed: boolean) => page.evaluate(async (ok) => {
    Reflect.get(window, 'completeCloneCopy')(ok);
    await new Promise<void>((resolve) => requestAnimationFrame(() => resolve()));
  }, allowed);
  await finishCopy(true);
  expect(await clone.getByRole('button', { name: 'Copied', exact: true }).count()).toBe(0);
  await expect(copy).toBeEnabled();
  await expect(clone.getByRole('status')).toBeEmpty();
  await copy.click();
  await finishCopy(true);
  await expect(clone.getByRole('status')).toHaveText('Copied to clipboard.');
  await clone.getByRole('button', { name: 'Copied', exact: true }).click();
  await page.mouse.click(1, 1);
  await expect(clone).toBeHidden();
  await trigger.click();
  await finishCopy(false);
  await expect(clone.getByRole('alert')).toHaveCount(0);
  await expect(clone.getByRole('status')).toBeEmpty();
  await expect(trigger).toBeFocused();
  expect(await page.evaluate(() => Reflect.get(window, 'cloneCopyWrites'))).toEqual([
    repository.lore_remote_url, `lore clone ${repository.lore_remote_url}`,
    `lore clone ${repository.lore_remote_url}`,
  ]);
});
