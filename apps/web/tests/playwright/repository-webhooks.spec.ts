import { expect, test } from './fixture';

const repo = {
  id: '00000000-0000-4000-8000-000000000051', project_id: '00000000-0000-4000-8000-000000000050',
  owner: 'river', slug: 'renderer', description: '', visibility: 'private', archived: false,
  issues_enabled: true, pulls_enabled: true, provisioning_state: 'active',
  lore_remote_name: 'river/renderer', lore_remote_url: null, created_at: '2026-12-01T00:00:00Z',
};
const user = { id: '00000000-0000-4000-8000-000000000053', username: 'river', email: 'river@example.test' };

for (const { width, theme } of [
  { width: 390, theme: 'dark' },
  { width: 1440, theme: 'light' },
] as const) {
  test(`production surface configures repository webhook event opt-ins at ${width}px (${theme})`, async ({ page, context, baseURL }) => {
    if (!baseURL) throw Error('Preview URL is required');
    await page.setViewportSize({ width, height: 860 });
    await page.emulateMedia({ colorScheme: theme });
    await context.addCookies([{ name: 'sourcelab_csrf', value: 'webhook-fixture-csrf', url: baseURL }]);
    const path = `**/api/v1/repos/${repo.id}`;
    await page.route('**/api/v1/auth/me', (route) => route.fulfill({ json: { user } }));
    await page.route('**/api/v1/instance', (route) => route.fulfill({ json: { name: 'SourceLab', allow_public_registration: true, default_repository_visibility: 'private' } }));
    await page.route('**/api/v1/repos/by-path/river/renderer', (route) => route.fulfill({ json: repo }));
    let admin = true;
    await page.route(`${path}/settings*`, (route) => admin ? route.fulfill({ json: {
      repository: repo, owner: user, collaborators: [], default_branch_supported: false,
      storage: { storage_bytes: 0, revision_count: 0, latest_revision: '', stats_available: false },
    } }) : route.fulfill({ status: 403, json: { error: 'Repository administration permission required' } }));
    await page.route(`${path}/permissions`, (route) => route.fulfill({ json: {
      can_view: true, can_write: true, can_admin: admin, can_create_issue: true,
      archived: false, issues_enabled: true, pulls_enabled: true,
    } }));
    await page.route(`${path}/open-counts`, (route) => route.fulfill({ json: { open_issues: 0, open_pull_requests: 0 } }));
    await page.route('**/api/v1/user/work/recent', (route) => route.fulfill({ status: 204 }));
    const secret = 'public-fixture-string-not-a-real-signing-secret';
    const events = ['release.published', 'pull_request.opened', 'pull_request.source_updated', 'branch.tip_changed'];
    const endpoint = { id: 'fixture-hook', url: 'https://ci.example.com/webhook', dropped: 0, events: [events[0]] };
    let exists = false;
    let deliveryState = 'queued';
    let retries = 0;
    let ping = false;
    let deliveryPolicy = 'instance_policy';
    await page.route(`${path}/webhooks**`, (route) => {
      const req = route.request();
      const endpointPath = new URL(req.url()).pathname;
      if (req.method() !== 'GET') expect(req.headers()['x-csrf-token']).toBe('webhook-fixture-csrf');
      if (endpointPath.endsWith('/ping')) {
        ping = true;
        return route.fulfill({ status: 202, json: { queued: true } });
      }
      if (endpointPath.endsWith('/retry')) {
        expect(req.method()).toBe('POST');
        expect(endpointPath).toMatch(/fixture-hook\/deliveries\/fixture-delivery\/retry$/);
        expect(deliveryState).toBe('failed');
        retries += 1;
        deliveryState = 'queued';
        return route.fulfill({ status: 202, json: { queued: true } });
      }
      if (endpointPath.endsWith('/deliveries')) return route.fulfill({ json: { delivery_pause_reason: deliveryPolicy, items: ping ? [{
        id: 'fixture-delivery', event: 'ping', state: deliveryState, attempts: deliveryState === 'delivered' ? 2 : (retries || deliveryState === 'failed' ? 1 : 0),
        next_attempt_unix: 0, created_unix: 1800000000, status_code: deliveryState === 'delivered' ? 204 : (deliveryState === 'failed' ? 503 : 0), error: '',
        can_retry: deliveryState === 'failed' && retries === 0,
      }] : [] } });
      if (req.method() === 'DELETE') {
        exists = false;
        return route.fulfill({ status: 204 });
      }
      if (req.method() === 'POST') {
        expect(req.postDataJSON()).toEqual({ url: endpoint.url, secret, events: [events[0]] });
        exists = true;
        return route.fulfill({ status: 201, json: endpoint });
      }
      if (req.method() === 'PATCH') {
        expect(req.postDataJSON()).toEqual({ events: [events[0], events[1], events[2], events[3]] });
        endpoint.events = req.postDataJSON().events;
        return route.fulfill({ json: endpoint });
      }
      return route.fulfill({ json: { items: exists ? [endpoint] : [], events, delivery_pause_reason: deliveryPolicy } });
    });

    await page.goto('/river/renderer/settings/webhooks');
    await expect(page.getByRole('heading', { name: 'Webhooks' })).toBeVisible();
    await expect(page.getByText('Outbound webhook delivery is paused', { exact: false })).toBeVisible();
    await expect(page.getByLabel('Release published', { exact: true })).toBeChecked();
    await expect(page.getByLabel('Observed branch tip changed', { exact: true })).not.toBeChecked();
    await page.getByLabel('Public HTTPS endpoint').fill(endpoint.url);
    await page.getByLabel('Signing secret').fill(secret);
    await page.getByRole('button', { name: 'Add webhook' }).click();
    await expect(page.getByText(endpoint.url)).toBeVisible();
    await expect(page.getByLabel('Signing secret')).toHaveValue('');
    await page.getByRole('button', { name: 'Edit events' }).click();
    const editor = page.getByRole('article');
    await expect(editor.getByLabel('Pull request opened')).not.toBeChecked();
    await editor.getByLabel('Pull request opened').check();
    await editor.getByLabel('Pull request source refreshed').check();
    await expect(editor.getByLabel('Observed branch tip changed')).not.toBeChecked();
    await editor.getByLabel('Observed branch tip changed').check();
    await editor.getByRole('button', { name: 'Save events' }).click();
    await expect(editor.getByText(/pull_request.source_updated/)).toBeVisible();
    await page.reload();
    await expect(editor.getByText(/branch\.tip_changed/)).toBeVisible();
    await editor.getByRole('button', { name: 'Edit events' }).click();
    await expect(editor.getByLabel('Observed branch tip changed')).toBeChecked();
    await expect(editor.getByLabel('Release published')).toBeChecked();
    await page.getByRole('button', { name: 'Send test delivery' }).click();
    await expect(page.getByText('Test delivery queued.', { exact: false })).toBeVisible();
    await expect(page.getByRole('list', { name: 'Recent webhook deliveries' })).toContainText('queued');
    deliveryState = 'failed';
    await page.getByRole('button', { name: 'Refresh deliveries' }).click();
    await expect(page.getByRole('list', { name: 'Recent webhook deliveries' })).toContainText('HTTP 503');
    await page.getByRole('button', { name: 'Retry delivery' }).click();
    await expect(page.getByText('Retry queued for the original delivery.')).toBeVisible();
    await expect(page.getByRole('list', { name: 'Recent webhook deliveries' })).toContainText('queued');
    await expect(page.getByRole('button', { name: 'Retry delivery' })).toHaveCount(0);
    expect(retries).toBe(1);
    deliveryPolicy = 'instance_read_only';
    await page.getByRole('button', { name: 'Refresh deliveries' }).click();
    await expect(page.getByText('This instance is read-only.', { exact: false })).toBeVisible();
    for (const name of ['Send test delivery', 'Add webhook', 'Remove webhook', 'Edit events']) {
      await expect(page.getByRole('button', { name, exact: true })).toHaveCount(0);
    }
    await expect(page.getByRole('list', { name: 'Recent webhook deliveries' })).toContainText('queued');
    deliveryPolicy = '';
    deliveryState = 'delivered';
    await page.getByRole('button', { name: 'Refresh deliveries' }).click();
    await expect(page.getByRole('list', { name: 'Recent webhook deliveries' })).toContainText('delivered');
    await page.getByRole('button', { name: 'Remove webhook', exact: true }).click();
    await page.getByRole('button', { name: 'Confirm remove webhook' }).click();
    await expect(page.getByText('No webhooks configured.')).toBeVisible();
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
    admin = false;
    await page.reload();
    await expect(page.getByRole('alert')).toContainText('Repository administration permission required');
    await expect(page.getByRole('button', { name: 'Add webhook' })).toHaveCount(0);
  });
}
