import { expect, test } from './fixture';
import { themeToken } from './theme-token';

const api = '/api/v1/admin/access-groups';
const team = {
  id: '00000000-0000-4000-8000-000000000011', name: 'Audio', revision: '00000000-0000-4000-8000-000000000012',
  team_id: '00000000-0000-4000-8000-000000000013', team: 'Studio', team_slug: 'studio',
  owner_membership_id: '00000000-0000-4000-8000-000000000014', owner_username: 'previous-owner',
  owner_active: true, member_count: 2, active_member_count: 2, repository_count: 1,
};
const newOwner = '00000000-0000-4000-8000-000000000015';
const nextRevision = '00000000-0000-4000-8000-000000000016';
for (const viewport of [{ width: 390, height: 830, mode: 'dark' }, { width: 1440, height: 900, mode: 'light' }] as const) {
  test(`production surface manages instance teams at ${viewport.width}px`, async ({ page, context, baseURL }) => {
    if (!baseURL) throw new Error('Preview URL is required');
    await page.setViewportSize(viewport);
    await page.emulateMedia({ colorScheme: viewport.mode });
    await context.addCookies([{ name: 'sourcelab_csrf', value: 'teams-csrf', url: baseURL }]);
    const current = { ...team };
    let administrator = true;
    let listing = 0;
    let releaseRename!: () => void;
    const renameGate = new Promise<void>((resolve) => { releaseRename = resolve; });
    await page.route('**/api/v1/auth/me', (route) => route.fulfill({ json: { user: {
      id: '00000000-0000-4000-8000-000000000017', username: 'operator', email: 'admin@example.test', is_admin: administrator,
    } } }));
    await page.route('**/api/v1/instance', (route) => route.fulfill({ json: { name: 'SourceLab', allow_public_registration: true, default_repository_visibility: 'private' } }));
    await page.route(`**${api}**`, async (route) => {
      const req = route.request();
      const url = new URL(req.url());
      if (req.method() === 'PATCH') {
        expect(req.headers()['x-csrf-token']).toBe('teams-csrf');
        const payload = req.postDataJSON();
        expect(payload.revision).toBe(current.revision);
        if (payload.name) {
          await renameGate;
          current.name = payload.name;
        } else {
          expect(payload.owner_membership_id).toBe(newOwner);
          current.owner_membership_id = newOwner;
          current.owner_username = 'active-teammate';
        }
        current.revision = nextRevision;
        return route.fulfill({ json: current });
      }
      if (url.pathname.endsWith('/owners')) return route.fulfill({
        json: { revision: current.revision, items: [{ membership_id: newOwner, username: 'active-teammate' }] },
      });
      listing++;
      if (url.searchParams.get('after')) return route.fulfill({ json: { items: [], next_after: null } });
      if (url.searchParams.get('q')) expect(url.searchParams.get('q')).toBe('Studio');
      return route.fulfill({ json: { items: [current], next_after: current.id } });
    });

    await page.goto('/admin/access-groups');
    await expect(page.getByRole('heading', { name: 'Access groups', exact: true })).toBeVisible();
    await expect(page.getByText('previous-owner')).toBeVisible();
    await page.getByLabel('Search access groups, teams, or owners').fill('Studio');
    await page.getByRole('button', { name: 'Search', exact: true }).click();
    await page.getByRole('button', { name: 'Load more access groups' }).click();
    await expect(page.getByRole('button', { name: 'Load more access groups' })).toHaveCount(0);
    const rename = page.getByRole('button', { name: 'Rename', exact: true });
    const editor = page.getByRole('dialog');
    const name = editor.getByLabel('Access group name');
    await rename.focus();
    await page.keyboard.press('Enter');
    await expect(name).toBeFocused();
    await expect(editor).toHaveClass(/overlay-glass/);
    await expect(editor).toHaveCSS('border-radius', await themeToken(page, 'border-radius', '--radius-panel'));
    await expect(editor.getByRole('button', { name: 'Save name' })).toBeDisabled();
    await name.fill('Discard this draft');
    await page.mouse.click(4, 4);
    await expect(editor).toBeHidden();
    await expect(rename).toBeFocused();
    await rename.click();
    await expect(name).toHaveValue('Audio');
    await page.keyboard.press('Escape');
    await expect(editor).toBeHidden();
    await expect(rename).toBeFocused();
    await page.keyboard.press('Enter');
    await expect(name).toHaveValue('Audio');
    await rename.evaluate((button) => {
      if (!(button instanceof HTMLButtonElement)) throw new Error('Expected a rename button');
      document.querySelector<HTMLDialogElement>('dialog:modal')?.requestClose();
      button.click();
    });
    await expect(name).toBeFocused();
    await expect(name).toHaveValue('Audio');
    await name.fill('Audio-Design');
    await editor.getByRole('button', { name: 'Save name' }).click();
    try {
      await expect(editor.getByRole('button', { name: 'Saving…' })).toBeDisabled();
      await page.mouse.click(4, 4);
      await page.keyboard.press('Escape');
      await expect(editor).toBeVisible();
    } finally {
      releaseRename();
    }
    await expect(editor).toBeHidden();
    await expect(page.getByRole('heading', { name: 'Audio-Design' })).toBeVisible();
    await page.getByRole('button', { name: 'Transfer ownership' }).click();
    await editor.getByLabel('New access group owner').selectOption(newOwner);
    await editor.getByRole('button', { name: 'Confirm ownership change' }).click();
    await expect(editor).toBeHidden();
    await expect(page.getByRole('article').getByText('active-teammate', { exact: true })).toBeVisible();
    await page.reload();
    await expect(page.getByRole('article').getByText('active-teammate', { exact: true })).toBeVisible();
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(viewport.width);
    administrator = false;
    const before = listing;
    await page.reload();
    await expect(page.getByRole('alert')).toContainText('Only instance administrators');
    expect(listing).toBe(before);
  });
}
