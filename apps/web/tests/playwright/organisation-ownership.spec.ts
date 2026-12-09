import { expect, test } from '@playwright/test';
import type { OrganisationMembership } from '../../src/lib/api/organisations';

const org = '00000000-0000-4000-8000-000000000091';
const owner = '00000000-0000-4000-8000-000000000092';
const successor = '00000000-0000-4000-8000-000000000093';
const entry = '00000000-0000-4000-8000-000000000095';
const created_at = '2026-12-09T00:00:00Z';

for (const { width, theme } of [{ width: 390, theme: 'dark' }, { width: 1440, theme: 'light' }] as const) {
  test(`production surface confirms organisation ownership transfer at ${width}px (${theme})`, async ({ page, context, baseURL }) => {
    if (!baseURL) throw Error('Preview URL is required');
    await page.setViewportSize({ width, height: 850 });
    await page.emulateMedia({ colorScheme: theme });
    await context.addCookies([{ name: 'sourcelab_csrf', value: 'ownership-test-csrf', url: baseURL }]);
    const path = `**/api/v1/organisations/${org}`;
    let currentUser = owner;
    let requests = 0;
    const previous_owner: OrganisationMembership = {
      id: '00000000-0000-4000-8000-000000000094', organisation_id: org, user_id: owner, username: 'fern', role: 'owner', created_at,
    };
    const new_owner: OrganisationMembership = {
      id: entry, organisation_id: org, user_id: successor, username: 'river', role: 'developer', created_at,
    };
    await page.route('**/api/v1/auth/me', (route) => route.fulfill({ json: {
      user: { id: currentUser, username: currentUser === owner ? 'fern' : 'river', email: 'fixture@example.test' },
    } }));
    await page.route('**/api/v1/instance', (route) => route.fulfill({ json: {
      name: 'SourceLab', default_repository_visibility: 'private', allow_public_registration: true,
    } }));
    await page.route('**/api/v1/user/work/directory?*', (route) => route.fulfill({ json: { items: [], next_offset: null } }));
    await page.route(path, (route) => route.fulfill({ json: { id: org, name: 'Open Lab', slug: 'open-lab', created_at } }));
    await page.route(`${path}/members`, (route) => route.fulfill({ json: [previous_owner, new_owner] }));
    await page.route(`${path}/ownership-transfer`, (route) => {
      expect(currentUser).toBe(owner);
      expect(route.request().method()).toBe('POST');
      expect(route.request().headers()['x-csrf-token']).toBe('ownership-test-csrf');
      expect(route.request().postDataJSON()).toEqual({ membership_id: entry, confirm_username: 'river' });
      requests += 1;
      if (requests === 1) return route.fulfill({ status: 409, json: { error: 'The selected account is temporarily unavailable.' } });
      previous_owner.role = 'guest';
      new_owner.role = 'owner';
      return route.fulfill({ json: { previous_owner, new_owner } });
    });

    await page.goto(`/dashboard/directory?view=organisation&id=${org}`);
    await page.getByRole('button', { name: 'Members', exact: true }).click();
    const open = page.getByRole('button', { name: 'Transfer ownership to river' });
    await open.click();
    const form = page.getByRole('form', { name: 'Transfer ownership to river' });
    await expect(form.getByText(/Existing team grants, direct repository access and repository ownership do not change/)).toBeVisible();
    const confirm = form.getByRole('button', { name: 'Confirm ownership transfer' });
    await expect(confirm).toBeDisabled();
    await expect(form.getByLabel('Type river to confirm')).toBeFocused();
    await form.getByLabel('Type river to confirm').fill('River');
    await expect(confirm).toBeDisabled();
    await form.getByRole('button', { name: 'Cancel transfer' }).click();
    await expect(open).toBeFocused();
    expect(requests).toBe(0);
    await open.click();
    await form.getByLabel('Type river to confirm').fill('river');
    await confirm.click();
    await expect(page.getByRole('alert')).toContainText('The selected account is temporarily unavailable.');
    await expect(page.getByRole('button', { name: 'Teams', exact: true })).toBeVisible();
    await confirm.click();
    await expect(page.getByRole('status')).toContainText('Transferred organisation ownership to river.');
    await expect(page.getByText(/Your role: guest/)).toBeVisible();
    await expect(page.getByRole('button', { name: 'Teams', exact: true })).toHaveCount(0);
    await expect(page.getByRole('button', { name: 'Add member', exact: true })).toHaveCount(0);
    await expect(open).toHaveCount(0);
    expect(requests).toBe(2);
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);

    currentUser = successor;
    await page.reload();
    await page.getByRole('button', { name: 'Members', exact: true }).click();
    await expect(page.getByText(/Your role: owner/)).toBeVisible();
    await expect(page.getByRole('button', { name: 'Teams', exact: true })).toBeVisible();
    await expect(page.getByRole('button', { name: 'Transfer ownership to fern' })).toBeVisible();
  });
}
