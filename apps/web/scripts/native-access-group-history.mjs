import assert from 'node:assert/strict';
import { join } from 'node:path';
import { chromium, expect } from '@playwright/test';

const [origin, mode] = process.argv.slice(2);
const readOnly = mode === 'true';
const api = '/api/v1/admin/access-groups';
const browser = await chromium.launch({
  args: ['--no-sandbox'],
  ...(process.env.SOURCELAB_TEST_CHROMIUM ? { executablePath: process.env.SOURCELAB_TEST_CHROMIUM } : {}),
});
try {
  for (const [width, colorScheme] of [[1440, 'light'], [390, 'dark']]) {
    const page = await browser.newPage({ viewport: { width, height: 850 }, colorScheme });
    const login = async (name) => {
      const r = await page.request.post(`${origin}/api/v1/auth/login`, {
        headers: { Origin: origin },
        data: { email: `${name}@fixture.test`, password: 'disposable-audit-password' },
      });
      assert.equal(r.status(), 200, await r.text());
    };
    await login('audit-admin');
    const cookies = await page.context().cookies(origin);
    const csrf = cookies.find((c) => c.name === 'sourcelab_csrf');
    assert.ok(csrf);
    const headers = { Origin: origin, 'X-CSRF-Token': csrf.value };
    const post = async (path, data) => {
      const r = await page.request.post(origin + path, { headers, data });
      assert.equal(r.status(), 201, await r.text());
      return r.json();
    };
    const originalName = `Audio-${width}`;
    const finalName = `Sound-${width}`;
    if (!readOnly) {
      const team = await post('/api/v1/teams', { slug: `studio-${width}`, name: `Studio-${width}` });
      const member = await post(`/api/v1/teams/${team.id}/members`, { username: 'audit-member', role: 'developer' });
      await post(`/api/v1/teams/${team.id}/access-groups`, {
        name: originalName, membership_ids: [member.id], repositories: [],
      });
    }
    const r = await page.request.get(origin + api, { params: { q: readOnly ? finalName : originalName } });
    assert.equal(r.status(), 200, await r.text());
    const { items: [group] } = await r.json();
    const url = `${origin}${api}/${group.id}/history`;
    await page.goto(`${origin}/admin/access-groups`);
    const card = (name) => page.getByRole('article').filter({ has: page.getByRole('heading', { name, exact: true }) });
    const dialog = page.getByRole('dialog');
    if (!readOnly) {
      const row = card(originalName);
      const history = row.getByRole('button', { name: 'View history' });
      await history.click();
      await expect(dialog.getByText('No administrative changes have been recorded for this access group.')).toBeVisible();
      await page.keyboard.press('Escape');
      await expect(history).toBeFocused();
      await row.getByRole('button', { name: 'Rename' }).click();
      await dialog.getByLabel('Access group name').fill(finalName);
      await dialog.getByRole('button', { name: 'Save name' }).click();
      await card(finalName).getByRole('button', { name: 'Transfer ownership' }).click();
      await dialog.getByLabel('New access group owner').selectOption({ label: 'audit-member' });
      await dialog.getByRole('button', { name: 'Confirm ownership change' }).click();
      await expect(card(finalName).getByText('audit-member', { exact: true })).toBeVisible();
    } else {
      await expect(page.getByText('This instance is read-only. You can still view access group history.')).toBeVisible();
      await expect(card(finalName).getByRole('button')).toHaveCount(1);
      const blocked = await page.request.patch(`${origin}${api}/${group.id}`, {
        headers, data: { revision: group.revision, name: 'Must-not-change' },
      });
      assert.equal(blocked.status(), 403);
    }
    const history = card(finalName).getByRole('button', { name: 'View history' });
    if (!readOnly) {
      // Only the one failure is injected. Retry must recover real persisted rows.
      await page.route(url, (route) => route.fulfill({ status: 503, json: { error: 'Transient fixture failure' } }), { times: 1 });
    }
    await history.click();
    if (!readOnly) {
      await expect(dialog.getByRole('alert')).toContainText('Could not load change history');
      await dialog.getByRole('button', { name: 'Retry' }).click();
    }
    const entries = dialog.getByRole('listitem');
    await expect(entries).toHaveCount(2);
    await expect(entries.first()).toContainText('Ownership transferred');
    await expect(entries.last()).toContainText('Access group renamed');
    await expect(entries.first()).toContainText('Administrator (current username): audit-admin');
    assert.equal(await page.evaluate(() => document.documentElement.scrollWidth), width);
    assert.ok(await dialog.evaluate((node) => node.scrollWidth <= node.clientWidth && node.getBoundingClientRect().left >= 0));
    if (process.env.SOURCELAB_TEST_SCREENSHOT_DIR && readOnly) {
      await page.screenshot({ path: join(process.env.SOURCELAB_TEST_SCREENSHOT_DIR, `access-group-history-${width}.png`) });
    }
    await dialog.getByRole('button', { name: 'Close' }).click();
    await expect(history).toBeFocused();

    await login('audit-member');
    await page.reload();
    await expect(page.getByRole('alert')).toContainText('Only instance administrators');
    await expect(page.getByRole('button', { name: 'View history' })).toHaveCount(0);
    const denied = await page.request.get(url);
    assert.equal(denied.status(), 403);
    assert.equal(denied.headers()['cache-control'], 'private, no-store');
    await page.close();
    console.log(`Verified history for administrator and denied group member: ${width}px, ${colorScheme}, read-only=${readOnly}.`);
  }
} finally {
  await browser.close();
}
