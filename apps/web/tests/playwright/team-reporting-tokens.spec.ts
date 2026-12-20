import { expect, test } from './fixture';

const team = '00000000-0000-4000-8000-000000000151';
const user = '00000000-0000-4000-8000-000000000152';
const repo = { id: '00000000-0000-4000-8000-000000000153', project: 'main', slug: 'selected', visibility: 'private' };
const token = '00000000-0000-4000-8000-000000000154';
const scope = 'team:issues:read';

test('Team reporting token selection is explicit and the one-time value is not listed again', async ({ page, context, baseURL }, info) => {
  test.skip(info.project.name !== 'preview', 'Uses the explicit frontend request contract.');
  if (!baseURL) throw Error('Preview URL is required.');
  const created_at = '2026-12-17T00:00:00Z';
  const teamURL = `**/api/v1/teams/${team}`;
  const root = `${teamURL}/access-tokens`;
  const record = {
    id: token, name: 'Daily report', issuer_id: user, scopes: [scope], repositories: [repo],
    created_at: Math.trunc(Date.now() / 1000), expires_at: Math.trunc(Date.now() / 1000) + 86400, revoked_at: 0,
  };
  await context.addCookies([{ name: 'sourcelab_csrf', value: 'reporting-test-csrf', url: baseURL }]);
  await page.route('**/api/v1/auth/me', (route) => route.fulfill({ json: { user: { id: user, username: 'owner', email: 'owner@example.test' } } }));
  await page.route('**/api/v1/user/work/directory?*', (route) => route.fulfill({ json: { items: [], next_offset: null } }));
  await page.route(teamURL, (route) => route.fulfill({ json: { id: team, name: 'Reporting', slug: 'reporting', created_at } }));
  await page.route(`${teamURL}/members`, (route) => route.fulfill({ json: [{
    id: '00000000-0000-4000-8000-000000000155', team_id: team, user_id: user, username: 'owner', role: 'owner', created_at,
  }] }));
  await page.route(`${root}/repositories?*`, (route) => route.fulfill({ json: { items: [repo], next_after: '' } }));
  let issued = false;
  await page.route(root, (route) => {
    if (route.request().method() === 'GET') return route.fulfill({ json: issued ? [record] : [] });
    expect(route.request().method()).toBe('POST');
    expect(route.request().headers()['x-csrf-token']).toBe('reporting-test-csrf');
    expect(route.request().postDataJSON()).toEqual({ name: record.name, scopes: [scope], repository_ids: [repo.id], expires_in_days: 30 });
    issued = true;
    return route.fulfill({ status: 201, json: { ...record, token: 'sl_team_report_preview-fixture' } });
  });

  await page.route(`${root}/${token}`, (route) => {
    expect(route.request().method()).toBe('DELETE');
    expect(route.request().headers()['x-csrf-token']).toBe('reporting-test-csrf');
    return route.fulfill({ status: 503, json: { error: 'Revocation is unavailable.' } });
  });

  await page.goto(`/dashboard/directory?view=team&id=${team}`);
  await page.getByRole('button', { name: 'Reporting tokens' }).click();
  await page.getByRole('textbox', { name: 'Token name' }).fill(record.name);
  const issue = page.getByRole('button', { name: 'Issue token', exact: true });
  await expect(issue).toBeDisabled();
  await page.getByRole('checkbox', { name: 'Read selected repositories’ issues' }).check();
  await expect(issue).toBeDisabled();
  await page.getByRole('button', { name: 'Find repositories' }).click();
  await page.getByRole('checkbox', { name: 'main/selected (private)' }).check();
  await issue.click();
  const secret = page.getByRole('textbox', { name: 'New token (shown once)' });
  await expect(secret).toHaveValue('sl_team_report_preview-fixture');
  await page.getByRole('button', { name: 'Done' }).click();
  await expect(secret).toHaveCount(0);
  await expect(page.getByRole('button', { name: 'Revoke Daily report' })).toBeVisible();
  await page.reload();
  await page.getByRole('button', { name: 'Reporting tokens' }).click();
  await expect(page.getByRole('button', { name: 'Revoke Daily report' })).toBeVisible();
  await expect(secret).toHaveCount(0);
  await page.getByRole('button', { name: 'Revoke Daily report' }).click();
  const confirmation = page.getByRole('dialog', { name: 'Revoke reporting access' });
  await confirmation.getByRole('button', { name: 'Confirm revoke' }).click();
  await expect(confirmation.getByRole('alert')).toHaveText('Revocation is unavailable.');
  await expect(page.getByText('Team reporting token revoked.', { exact: true })).toHaveCount(0);
});
