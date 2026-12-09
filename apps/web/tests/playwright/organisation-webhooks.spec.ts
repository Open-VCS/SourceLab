import { expect, test } from '@playwright/test';

const org = '00000000-0000-4000-8000-000000000090';
const owner = '00000000-0000-4000-8000-000000000091';
const guest = '00000000-0000-4000-8000-000000000092';
const created = '2026-12-08T14:00:00Z';
const details = { id: org, name: 'Hook Studio', slug: 'hook-studio', created_at: created };
const url = 'https://hooks.example.test/releases';
const secret = 'disposable-organisation-fixture-secret';

for (const { width, theme } of [{ width: 390, theme: 'dark' }, { width: 1440, theme: 'light' }] as const) {
  test(`production surface manages organisation webhooks at ${width}px (${theme})`, async ({ page, context, baseURL }) => {
    if (!baseURL) throw Error('Preview URL required');
    await page.setViewportSize({ width, height: 850 });
    await page.emulateMedia({ colorScheme: theme });
    await context.addCookies([{ name: 'sourcelab_csrf', value: 'org-webhooks', url: baseURL }]);
    const api = `**/api/v1/organisations/${org}`;
    let actor = owner;
    let added = false;
    let ping = false;
    let paused = false;
    await page.route('**/api/v1/auth/me', (route) => route.fulfill({ json: { user: { id: actor, username: 'fixture', email: 'fixture@example.test' } } }));
    await page.route('**/api/v1/instance', (route) => route.fulfill({ json: { name: 'SourceLab', allow_public_registration: true, default_repository_visibility: 'private' } }));
    await page.route('**/api/v1/user/work/items?*', (route) => route.fulfill({ json: { items: [], counts: {}, next_offset: null } }));
    await page.route('**/api/v1/user/work/todos?*', (route) => route.fulfill({ json: { items: [], total: 0, next_offset: null } }));
    await page.route('**/api/v1/user/work/directory?*', (route) => route.fulfill({ json: { items: [], next_offset: null } }));
    await page.route(api, (route) => route.fulfill({ json: details }));
    await page.route(`${api}/members`, (route) => route.fulfill({ json: [
      { id: owner, user_id: owner, organisation_id: org, role: 'owner', username: 'owner', created_at: created },
      { id: guest, user_id: guest, organisation_id: org, role: 'guest', username: 'guest', created_at: created },
    ] }));
    await page.route(`${api}/webhooks**`, (route) => {
      const req = route.request();
      expect(actor).toBe(owner);
      const path = new URL(req.url()).pathname;
      const hook = { id: 'sample-hook', url, dropped: 0, events: ['release.published'], paused };
      if (req.method() !== 'GET') expect(req.headers()['x-csrf-token']).toBe('org-webhooks');
      if (path.endsWith('/ping')) {
        ping = true;
        return route.fulfill({ status: 202, json: { queued: true } });
      }
      if (path.endsWith('/deliveries')) return route.fulfill({ json: { items: ping ? [{
        id: 'ping', event: 'ping', state: 'queued', attempts: 0, status_code: 0, next_attempt_unix: 0, created_unix: 1800000000, error: '',
      }] : [] } });
      if (req.method() === 'POST') {
        expect(req.postDataJSON()).toEqual({ url, secret, events: ['release.published'] });
        added = true;
        return route.fulfill({ status: 201, json: hook });
      }
      if (req.method() === 'DELETE') {
        added = false;
        return route.fulfill({ status: 204 });
      }
      return route.fulfill({ json: { items: added ? [hook] : [], events: ['release.published'] } });
    });
    const orgPage = `/dashboard/directory?view=organisation&id=${org}`;
    const tab = page.getByRole('button', { name: 'Webhooks', exact: true });
    await page.goto(orgPage);
    await tab.click();
    const pane = page.getByRole('region', { name: 'Organisation webhooks' });
    await expect(pane.getByText('including private repositories', { exact: false })).toBeVisible();
    await pane.getByLabel('Public HTTPS endpoint').fill(url);
    await pane.getByLabel('Signing secret').fill(secret);
    await pane.getByRole('button', { name: 'Add webhook' }).click();
    await expect(pane.getByLabel('Signing secret')).toHaveValue('');
    await pane.getByRole('button', { name: 'Send test delivery' }).click();
    await expect(pane.getByRole('list', { name: 'Recent webhook deliveries' })).toContainText('queued');
    paused = true;
    await page.reload();
    await tab.click();
    await expect(pane.getByText('Paused because', { exact: false })).toBeVisible();
    await expect(pane.getByRole('button', { name: 'Send test delivery' })).toHaveCount(0);
    await pane.getByRole('button', { name: 'Remove webhook', exact: true }).click();
    await pane.getByRole('button', { name: 'Confirm remove webhook' }).click();
    await expect(pane.getByText('No webhooks configured.')).toBeVisible();
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
    actor = guest;
    await page.reload();
    await expect(page.getByRole('heading', { name: details.name, exact: true })).toBeVisible();
    await expect(tab).toHaveCount(0);
  });
}
