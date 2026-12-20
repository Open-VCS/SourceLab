import { expect, type Page, test } from './fixture';

const png = Buffer.from(
  'iVBORw0KGgoAAAANSUhEUgAAAAIAAAACCAYAAABytg0kAAAAEElEQVR4nGNg6DjzH4xhDABNPAlNgB7YMgAAAABJRU5ErkJggg==',
  'base64',
);
const iconURL = `/api/v1/instance/icon?v=${'a'.repeat(64)}`;
const key = 'instance.icon';

async function instance(page: Page, environment = false) {
  let value = environment
    ? `data:image/png;base64,${png.toString('base64')}`
    : '';
  let saves = 0;
  const field = () => ({
    key,
    section: 'instance',
    label: 'Instance icon',
    description: 'Custom site icon',
    type: 'string',
    value,
    default: '',
    editable: !environment,
    source: environment ? 'environment' : 'toml',
    ...(environment ? { environment: 'SOURCELAB_INSTANCE_ICON' } : {}),
    sensitive: false,
    restart_required: false,
    restart_pending: false,
  });
  await page.route('**/api/v1/auth/me', (route) =>
    route.fulfill({
      json: {
        user: {
          id: '00000000-0000-4000-8000-000000000001',
          username: 'river',
          email: 'river@example.test',
          is_admin: true,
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
        ...(value && { icon_url: iconURL }),
      },
    }),
  );
  await page.route('**/api/v1/instance/icon?**', (route) =>
    route.fulfill({ body: png, contentType: 'image/png' }),
  );
  await page.route('**/api/v1/admin/configuration', (route) => {
    if (route.request().method() === 'PATCH') {
      expect(route.request().headers()['x-csrf-token']).toBe('test-csrf');
      const body = route.request().postDataJSON();
      expect(body.revision).toBe(String(saves));
      value = body.changes[key];
      saves++;
    }
    return route.fulfill({
      json: { revision: String(saves), settings: [field()] },
    });
  });
  return { saves: () => saves };
}

test('production surface uploads and resets an instance icon without mobile overflow', async ({
  page,
  context,
  baseURL,
}) => {
  if (!baseURL) throw Error('Preview URL is required');
  await page.setViewportSize({ width: 390, height: 844 });
  await context.addCookies([
    { name: 'sourcelab_csrf', value: 'test-csrf', url: baseURL },
  ]);
  const fixture = await instance(page);
  await page.goto('/admin/settings');
  const upload = page.getByRole('button', { name: 'Choose instance icon' });
  const save = page.getByRole('button', { name: 'Save changes' });
  await expect(upload).toBeVisible();
  const invalidChooser = page.waitForEvent('filechooser');
  await upload.click();
  await (await invalidChooser).setFiles({
    name: 'example.svg',
    mimeType: 'image/svg+xml',
    buffer: Buffer.from('<svg/>'),
  });
  await expect(
    page.getByText('SVG and other formats are not supported.', {
      exact: false,
    }),
  ).toBeVisible();
  await expect(save).toBeDisabled();
  const validChooser = page.waitForEvent('filechooser');
  await upload.click();
  await (await validChooser).setFiles({
    name: 'example.png',
    mimeType: 'image/png',
    buffer: png,
  });
  await expect(
    page.getByText('Selected example.png.', { exact: false }),
  ).toBeVisible();
  await expect(
    page.getByRole('link', { name: 'SourceLab home' }).locator('img'),
  ).toHaveAttribute('src', '/branding/sourcelab.svg');
  await save.click();
  const brand = page
    .getByRole('link', { name: 'SourceLab home' })
    .locator('img');
  await expect(brand).toHaveAttribute('src', iconURL);
  await expect(page.locator('link[rel="icon"]')).toHaveAttribute(
    'href',
    iconURL,
  );
  await expect(page.getByAltText('Current instance icon')).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(
    390,
  );
  await page.reload();
  await expect(brand).toBeVisible();
  await page.getByRole('button', { name: 'Use default icon' }).click();
  await save.click();
  await expect(brand).toHaveAttribute('src', '/branding/sourcelab.svg');
  await expect(page.locator('link[rel="icon"]')).toHaveAttribute(
    'href',
    /branding\/sourcelab\.svg$/,
  );
  expect(fixture.saves()).toBe(2);
});

test('production surface shows configured icon as read-only when supplied by the environment', async ({
  page,
}) => {
  await instance(page, true);
  await page.goto('/admin/settings');
  await expect(page.getByAltText('Current instance icon')).toBeVisible();
  await expect(page.getByText('SOURCELAB_INSTANCE_ICON')).toBeVisible();
  await expect(
    page.getByRole('button', { name: 'Use default icon' }),
  ).toHaveCount(0);
  await expect(page.locator('input[type="file"]')).toHaveCount(0);
});

test('production surface goes directly to Your work from the signed-in brand', async ({
  page,
}) => {
  await instance(page);
  await page.goto('/admin/settings');
  const brand = page.getByRole('link', { name: 'SourceLab home' });
  await expect(brand).toHaveAttribute('href', /\/dashboard$/);
  const seen: string[] = [];
  page.on('framenavigated', (frame) => {
    if (frame === page.mainFrame()) seen.push(new URL(frame.url()).pathname);
  });
  await brand.click();
  await expect(page).toHaveURL(/\/dashboard$/);
  await expect(
    page.getByRole('navigation', { name: 'Your work', exact: true }),
  ).toBeVisible();
  expect(seen).toEqual(['/dashboard']);
});
