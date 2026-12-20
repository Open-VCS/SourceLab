import { type BrowserContext, expect, type Page, test } from './fixture';

const profileEndpoint = '**/api/v1/user/profile';
const username = 'river';
const initialName = 'Aurora Rendering, Cinematics and World Building Tools for Unreal Engine';
const revisedName = 'Aurora Lighting Tools';

async function openProfile(page: Page, context: BrowserContext, baseURL: string | undefined, firstWrite: Promise<200 | 503>) {
  if (!baseURL) throw new Error('Preview URL is required');
  await context.addCookies([{ name: 'sourcelab_csrf', value: 'profile-test-csrf', url: baseURL }]);
  await page.route('**/api/v1/auth/me', (request) => request.fulfill({ json: { user: {
    id: '00000000-0000-4000-8000-000000000042', username, email: 'river@example.test',
  } } }));
  const original = {
    display_name: initialName, bio: 'Building rendering and world editing tools for teams shipping large multiplayer games. '.repeat(3).trim(),
    readme: '', published: false,
  };
  let saved = original;
  let attempts = 0;
  await page.route(profileEndpoint, async (route) => {
    const request = route.request();
    if (request.method() === 'GET') return route.fulfill({ json: {
      ...saved, username, joined: '2025-01-01T00:00:00Z', repositories: [],
    } });
    expect(request.method()).toBe('PUT');
    expect(request.headers()['x-csrf-token']).toBe('profile-test-csrf');
    const payload = { ...original, display_name: revisedName };
    expect(request.postDataJSON()).toEqual(payload);
    attempts += 1;
    if (attempts === 1 && (await firstWrite) === 503) return route.fulfill({
      status: 503, json: { error: 'Could not save the profile. Try again.' },
    });
    saved = payload;
    return route.fulfill({ json: saved });
  });
  await page.route('**/api/v1/user/profile/contributions', (request) => request.fulfill({ json: {
    from: '2026-01-01', through: '2026-12-01', month: '2026-12', days: [], items: [], has_more: false,
  } }));
  await page.goto('/@me');
  await expect(page.getByRole('heading', { name: initialName })).toBeVisible();
  return () => attempts;
}

for (const [width, colorScheme] of [[320, 'dark'], [390, 'light'], [1440, 'dark'], [1440, 'light']] as const) {
  test(`keyboard profile editing starts and ends in the right place at ${width}px in ${colorScheme}`, async ({ page, context, baseURL }, info) => {
    test.skip(info.project.name !== 'preview', 'Uses the compiled frontend and isolated profile fixtures.');
    await page.setViewportSize({ width, height: width < 400 ? 568 : 900 });
    await page.emulateMedia({ colorScheme });
    const pending = Promise.withResolvers<200 | 503>();
    const attempts = await openProfile(page, context, baseURL, pending.promise);
    const editProfile = page.getByRole('button', { name: 'Edit profile' });
    const heading = page.getByRole('heading', { name: 'Edit profile' });
    const displayName = page.getByRole('textbox', { name: 'Display name' });

    await editProfile.press('Enter');
    await expect(heading).toBeFocused();
    await expect(heading).toBeInViewport({ ratio: 1 });
    await page.keyboard.press('Tab');
    await expect(displayName).toBeFocused();
    await displayName.fill('Not saving this draft');
    await page.getByRole('button', { name: 'Cancel' }).press('Enter');
    await expect(editProfile).toBeFocused();
    await expect(editProfile).toHaveAttribute('aria-expanded', 'false');
    await expect(page.getByRole('heading', { name: initialName })).toBeVisible();
    expect(attempts()).toBe(0);

    await editProfile.press('Enter');
    await expect(displayName).toHaveValue(initialName);
    await displayName.fill(revisedName);
    const saveProfile = page.getByRole('button', { name: 'Save profile' });
    await saveProfile.focus();
    try {
      await page.keyboard.press('Enter');
      await expect.poll(attempts).toBe(1);
      const saving = page.getByRole('button', { name: 'Saving…' });
      await expect(saving).toBeFocused();
      await expect(saving).toHaveAttribute('aria-disabled', 'true');
      await page.keyboard.press('Enter');
      await page.keyboard.press('Space');
      expect(attempts()).toBe(1);
    } finally {
      pending.resolve(503);
    }
    await expect(page.getByRole('alert')).toContainText('Could not save the profile');
    await expect(displayName).toHaveValue(revisedName);
    await expect(saveProfile).toBeFocused();
    await expect(saveProfile).toBeEnabled();
    await page.keyboard.press('Enter');
    await expect(editProfile).toBeFocused();
    await expect(page.getByRole('heading', { name: revisedName })).toBeVisible();
    await expect(page.getByRole('status').filter({ hasText: 'Profile saved.' })).toBeVisible();
    await page.reload();
    await expect(page.getByRole('heading', { name: revisedName })).toBeVisible();
    await expect(page.getByText('Private profile', { exact: true })).toBeVisible();
    expect(attempts()).toBe(2);
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
  });
}

test('does not move focus back to the editor trigger after the reader leaves during a save', async ({ page, context, baseURL }, info) => {
  test.skip(info.project.name !== 'preview', 'Needs controlled timing in the compiled frontend.');
  const pending = Promise.withResolvers<200 | 503>();
  const attempts = await openProfile(page, context, baseURL, pending.promise);
  await page.getByRole('button', { name: 'Edit profile' }).press('Enter');
  await page.getByRole('textbox', { name: 'Display name' }).fill(revisedName);
  const settings = page.getByRole('link', { name: 'Account settings' });
  try {
    await page.getByRole('button', { name: 'Save profile' }).focus();
    await page.keyboard.press('Enter');
    await expect.poll(attempts).toBe(1);
    await settings.focus();
    await expect(settings).toBeFocused();
  } finally {
    pending.resolve(200);
  }
  await expect(page.getByRole('heading', { name: 'Edit profile' })).toHaveCount(0);
  await expect(page.getByRole('heading', { name: revisedName })).toBeVisible();
  await expect(settings).toBeFocused();
  expect(attempts()).toBe(1);
});
