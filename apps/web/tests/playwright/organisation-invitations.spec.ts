import { expect, test } from '@playwright/test';
import type { OrganisationInvitation } from '../../src/lib/api/organisation-invitations';

const org = '00000000-0000-4000-8000-000000000471';
const owner = '00000000-0000-4000-8000-000000000472';
const recipient = '00000000-0000-4000-8000-000000000473';
const team = '00000000-0000-4000-8000-000000000474';
const revision = '00000000-0000-4000-8000-000000000475';
const id = '00000000-0000-4000-8000-000000000476';

for (const { width, theme } of [{ width: 390, theme: 'dark' }, { width: 1440, theme: 'light' }] as const) {
  test(`production surface sends and accepts in-app organisation invitations at ${width}px (${theme})`, async ({ page, context, baseURL }) => {
    if (!baseURL) throw Error('Preview URL is required');
    await page.setViewportSize({ width, height: 850 });
    await page.emulateMedia({ colorScheme: theme });
    await context.addCookies([{ name: 'sourcelab_csrf', value: 'invitation-csrf', url: baseURL }]);
    let actor = owner;
    let pending: OrganisationInvitation | undefined;
    let accepted = 0;
    await page.route('**/api/v1/auth/me', (route) => route.fulfill({ json: {
      user: { id: actor, username: actor === owner ? 'fern' : 'river', email: 'fixture@example.test' },
    } }));
    await page.route('**/api/v1/instance', (route) => route.fulfill({ json: {
      name: 'SourceLab', default_repository_visibility: 'private', allow_public_registration: true,
    } }));
    await page.route('**/api/v1/user/work/**', (route) => route.fulfill({ json: { items: [], next_offset: null, total: 0, counts: {} } }));
    await page.route('**/api/v1/organisations?ownership=owned', (route) => route.fulfill({ json: actor === owner ? [{
      id: org, slug: 'open-lab', name: 'Open Lab', created_at: '2026-12-09T00:00:00Z',
    }] : [] }));
    await page.route(`**/api/v1/organisations/${org}/teams`, (route) => route.fulfill({ json: {
      teams: [{ id: team, revision, name: 'Art', membership_ids: [], repository_ids: [] }], repositories: [],
    } }));
    await page.route(`**/api/v1/organisations/${org}/invitations**`, (route) => {
      const req = route.request();
      expect(actor).toBe(owner);
      if (req.method() === 'GET') return route.fulfill({ json: pending ? [pending] : [] });
      expect(req.headers()['x-csrf-token']).toBe('invitation-csrf');
      if (req.method() === 'POST') {
        expect(req.postDataJSON()).toEqual({ username: 'river', role: 'reporter', team_id: team, team_revision: revision });
        pending = {
          id, organisation_id: org, organisation_name: 'Open Lab', recipient: 'river', inviter: 'fern',
          role: 'reporter', team_id: team, team_name: 'Art', expires_at: 1800000000,
        };
      } else {
        expect(req.method()).toBe('DELETE');
        expect(new URL(req.url()).pathname).toContain(id);
        pending = undefined;
      }
      return route.fulfill({ status: 204 });
    });
    await page.route('**/api/v1/user/organisation-invitations**', (route) => {
      const req = route.request();
      if (req.method() === 'GET') return route.fulfill({ json: pending && actor === recipient ? [pending] : [] });
      expect(actor).toBe(recipient);
      expect(req.headers()['x-csrf-token']).toBe('invitation-csrf');
      expect(new URL(req.url()).pathname).toMatch(/\/00000000-0000-4000-8000-000000000476\/accept$/);
      expect(req.method()).toBe('POST');
      pending = undefined;
      accepted += 1;
      return route.fulfill({ status: 204 });
    });

    await page.goto('/dashboard/directory');
    await page.getByRole('link', { name: 'Organisation invitations' }).click();
    const send = async () => {
      await page.getByLabel('Username', { exact: true }).fill('river');
      await page.getByLabel('Role for new members').selectOption('reporter');
      await page.getByLabel('Team (optional)').selectOption(team);
      await page.getByRole('button', { name: 'Send invitation' }).click();
      await expect(page.getByRole('list', { name: 'Sent invitations' })).toContainText('Team: Art');
    };
    await send();
    await page.getByRole('button', { name: 'Revoke invitation' }).click();
    await expect(page.getByText('Revoked the invitation for river.')).toBeVisible();
    await expect(page.getByText('No pending invitations for this organisation.')).toBeVisible();
    await send();

    actor = recipient;
    await page.reload();
    const received = page.getByRole('list', { name: 'Received invitations' });
    await expect(received).toContainText('Open Lab');
    await expect(received).toContainText('Invited by fern');
    await expect(received).toContainText('Team: Art');
    await expect(page.getByRole('button', { name: 'Send invitation' })).toHaveCount(0);
    await received.getByRole('button', { name: 'Accept' }).click();
    await expect(page.getByText('Accepted the invitation to Open Lab.')).toBeVisible();
    await expect(page.getByRole('link', { name: 'Open organisation' })).toHaveAttribute('href', `/dashboard/directory?view=organisation&id=${org}`);
    await expect(page.getByText('No invitations waiting for you.')).toBeVisible();
    expect(accepted).toBe(1);
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
  });
}
