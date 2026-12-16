import { expect, test } from './fixture';
import type { TeamInvitation } from '../../src/lib/api/team-invitations';

const org = '00000000-0000-4000-8000-000000000471';
const owner = '00000000-0000-4000-8000-000000000472';
const recipient = '00000000-0000-4000-8000-000000000473';
const team = '00000000-0000-4000-8000-000000000474';
const revision = '00000000-0000-4000-8000-000000000475';
const id = '00000000-0000-4000-8000-000000000476';

for (const { width, theme } of [{ width: 390, theme: 'dark' }, { width: 1440, theme: 'light' }] as const) {
  test(`production surface sends and accepts in-app team invitations at ${width}px (${theme})`, async ({ page, context, baseURL }) => {
    if (!baseURL) throw Error('Preview URL is required');
    await page.setViewportSize({ width, height: 850 });
    await page.emulateMedia({ colorScheme: theme });
    await context.addCookies([{ name: 'sourcelab_csrf', value: 'invitation-csrf', url: baseURL }]);
    let actor = owner;
    let pending: TeamInvitation | undefined;
    let sent = 0;
    let accepted = 0;
    await page.route('**/api/v1/auth/me', (route) => route.fulfill({ json: {
      user: { id: actor, username: actor === owner ? 'fern' : 'river', email: 'fixture@example.test' },
    } }));
    await page.route('**/api/v1/instance', (route) => route.fulfill({ json: {
      name: 'SourceLab', default_repository_visibility: 'private', allow_public_registration: true,
    } }));
    await page.route('**/api/v1/user/work/**', (route) => route.fulfill({ json: { items: [], next_offset: null, total: 0, counts: {} } }));
    await page.route('**/api/v1/teams?ownership=owned', (route) => route.fulfill({ json: actor === owner ? [{
      id: org, slug: 'open-lab', name: 'Open Lab', created_at: '2026-12-09T00:00:00Z',
    }] : [] }));
    await page.route(`**/api/v1/teams/${org}/access-groups`, (route) => route.fulfill({ json: {
      access_groups: [{ id: team, revision, name: 'Art', membership_ids: [], repository_ids: [] }], repositories: [],
    } }));
    await page.route(`**/api/v1/teams/${org}/invitations**`, (route) => {
      const req = route.request();
      expect(actor).toBe(owner);
      if (req.method() === 'GET') return route.fulfill({ json: pending ? [pending] : [] });
      expect(req.headers()['x-csrf-token']).toBe('invitation-csrf');
      if (req.method() === 'POST') {
        sent += 1;
        expect(req.postDataJSON()).toEqual({ username: 'river', role: 'reporter', access_group_id: team, access_group_revision: revision });
        pending = {
          id, team_id: org, team_name: 'Open Lab', recipient: 'river', inviter: 'fern',
          role: 'reporter', access_group_id: team, access_group_name: 'Art', expires_at: 1800000000,
        };
      } else {
        expect(req.method()).toBe('DELETE');
        expect(new URL(req.url()).pathname).toContain(id);
        pending = undefined;
      }
      return route.fulfill({ status: 204 });
    });
    await page.route('**/api/v1/user/team-invitations**', (route) => {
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
    await page.getByRole('link', { name: 'Team invitations' }).click();
    await expect(page.getByText('The recipient must accept before the expiry shown on the invitation.', { exact: false })).toBeVisible();
    const send = async () => {
      await page.getByLabel('Username', { exact: true }).fill('river');
      await page.getByLabel('Role for new members').selectOption('reporter');
      await page.getByLabel('Access group (optional)').selectOption(team);
      await page.getByRole('button', { name: 'Send invitation' }).click();
    };
    const expectSent = async () => {
      await expect(page.getByRole('list', { name: 'Sent invitations' })).toContainText('Access group: Art');
      await expect(page.getByRole('list', { name: 'Sent invitations' })).toContainText('Expires');
    };
    await send();
    await expectSent();
    await page.getByRole('button', { name: 'Revoke invitation' }).click();
    await expect(page.getByText('Revoked the invitation for river.')).toBeVisible();
    await expect(page.getByText('No pending invitations for this team.')).toBeVisible();
    // The invitation was accepted by the server, but the follow-up read failed.
    await page.route(`**/api/v1/teams/${org}/access-groups`, (route) =>
      route.fulfill({ status: 503, json: { error: 'Groups temporarily unavailable.' } }), { times: 1 });
    await send();
    await expect(page.getByText('Sent an in-app invitation to river.')).toBeVisible();
    await expect(page.getByRole('alert')).toContainText('Groups temporarily unavailable.');
    await expect(page.getByText('No pending invitations for this team.')).toHaveCount(0);
    const draft = page.getByLabel('Username', { exact: true });
    await draft.fill('brook');
    await expect(page.getByRole('button', { name: 'Send invitation' })).toBeDisabled();
    await page.getByRole('button', { name: 'Retry sent invitations' }).press('Enter');
    await expectSent();
    await expect(page.getByRole('alert')).toHaveCount(0);
    await expect(page.getByRole('heading', { name: 'Sent invitations' })).toBeFocused();
    await expect(draft).toHaveValue('brook');
    await expect(page.getByRole('button', { name: 'Send invitation' })).toBeEnabled();
    expect(sent).toBe(2);

    actor = recipient;
    await page.reload();
    const received = page.getByRole('list', { name: 'Received invitations' });
    await expect(received).toContainText('Open Lab');
    await expect(received).toContainText('Invited by fern');
    await expect(received).toContainText('Access group: Art');
    await expect(page.getByRole('button', { name: 'Send invitation' })).toHaveCount(0);
    await received.getByRole('button', { name: 'Accept' }).click();
    await expect(page.getByText('Accepted the invitation to Open Lab.')).toBeVisible();
    await expect(page.getByRole('link', { name: 'Open team' })).toHaveAttribute('href', `/dashboard/directory?view=team&id=${org}`);
    await expect(page.getByText('No invitations waiting for you.')).toBeVisible();
    expect(accepted).toBe(1);
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
  });
}
