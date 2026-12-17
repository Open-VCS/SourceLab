import assert from 'node:assert/strict';
import { chromium, expect, request } from '@playwright/test';

const [origin, repository] = process.argv.slice(2);
const endpoint = '/api/v1/auth/personal-api-tokens';
const browser = await chromium.launch({
  args: ['--no-sandbox', '--mute-audio'],
  ...(process.env.SOURCELAB_TEST_CHROMIUM ? { executablePath: process.env.SOURCELAB_TEST_CHROMIUM } : {}),
});
try {
  for (const width of [1440, 390]) {
    const context = await browser.newContext({ baseURL: origin, viewport: { width, height: 860 } });
    const login = await context.request.post('/api/v1/auth/login', {
      headers: { Origin: origin },
      data: { email: 'owner@pat.fixture', password: 'disposable-fixture-password' },
    });
    assert.equal(login.status(), 200);
    const page = await context.newPage();
    await page.goto('/@me/preferences');
    await page.getByText('Manage personal API tokens', { exact: true }).click();
    const panel = page.getByRole('region', { name: 'Personal API tokens' });
    await panel.getByLabel('Find a repository').fill(repository);
    const matched = page.waitForResponse(res => new URL(res.url()).pathname === '/api/v1/search/repositories');
    await panel.getByRole('button', { name: 'Find repository' }).click();
    const result = await matched;
    assert.equal(result.status(), 200, await result.text());
    assert.ok((await result.json()).some(repo => repo.id === repository), 'The repository search omitted the selected fixture.');
    const picker = panel.getByRole('combobox', { name: 'Repository' });
    await expect(picker).toBeEnabled();
    await picker.selectOption(repository);
    await panel.getByLabel('Token name').fill(`Read automation ${width}`);
    await panel.getByRole('checkbox', { name: 'Read issues' }).check();
    const creation = page.waitForResponse(res => res.url().endsWith(endpoint) && res.request().method() === 'POST');
    await panel.getByRole('button', { name: 'Create personal API token' }).click();
    assert.equal((await creation).status(), 201);
    const key = await panel.getByRole('textbox', { name: 'New token' }).inputValue();
    assert.equal(key.startsWith('sl_personal_api_'), true);
    const api = await request.newContext({ baseURL: origin });
    const headers = { Authorization: `Bearer ${key}` };
    const issues = await api.get(`/api/v1/repos/${repository}/issues`, { headers });
    assert.equal(issues.status(), 200);
    assert.equal((await issues.json()).items[0]?.title, 'Read PAT fixture issue');
    assert.equal((await api.get(`/api/v1/repos/${repository}`, { headers })).status(), 401);
    assert.equal((await api.get('/api/v1/auth/me', { headers })).status(), 401);
    await panel.getByRole('button', { name: 'Hide token' }).click();
    await expect(panel.getByRole('textbox', { name: 'New token' })).toHaveCount(0);
    await panel.getByRole('button', { name: `Revoke Read automation ${width}` }).click();
    await panel.getByRole('button', { name: 'Confirm revoke token' }).click();
    await expect(panel.getByRole('status')).toHaveText('Personal API token revoked.');
    assert.equal((await api.get(`/api/v1/repos/${repository}/issues`, { headers })).status(), 401);
    assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true);
    await api.dispose();
    await context.close();
    console.log(`Verified real personal token issue, scope and revocation at ${width}px.`);
  }
} finally {
  await browser.close();
}
