import assert from 'node:assert/strict';
import { chromium, expect } from '@playwright/test';

const [baseURL, repoName, desktop, mobile] = process.argv.slice(2);
const browser = await chromium.launch({
  ...(process.env.SOURCELAB_TEST_CHROMIUM ? { executablePath: process.env.SOURCELAB_TEST_CHROMIUM } : {}),
  args: ['--no-sandbox'],
});

try {
  for (const [width, colorScheme, pull] of [[1440, 'light', desktop], [390, 'dark', mobile]]) {
    const session = await browser.newContext({ baseURL, colorScheme, viewport: { width, height: 900 } });
    const page = await session.newPage();
    const path = `/${repoName}/pulls/${pull}`;
    await page.goto(`/sign-in?return_to=${encodeURIComponent(path)}`);
    await page.getByLabel('Email', { exact: true }).fill('conflictwriter@example.test');
    await page.getByLabel('Password', { exact: true }).fill('disposable-writer-password');
    await page.getByRole('button', { name: 'Sign in', exact: true }).click();
    await page.waitForURL(url => url.pathname === path);
    const open = page.getByRole('button', { name: 'Resolve conflicts', exact: true });
    const status = page.getByRole('region', { name: 'Lore merge conflicts' });
    await expect(status).toContainText('1 conflicted file', { timeout: 25000 });
    await open.click();
    const editor = page.getByRole('dialog', { name: 'Resolve conflicts' });
    await expect(editor.getByLabel('Source text')).toHaveValue('source version\n');
    await expect(editor.getByLabel('Target text')).toHaveValue('target version\n');
    const save = editor.getByRole('button', { name: 'Save resolutions' });
    await expect(save).toBeDisabled();
    await editor.getByRole('button', { name: 'Use source' }).click();
    if (width === 390) await editor.getByLabel('Resolved content for conflict.txt').fill('Custom mobile resolution\n');
    assert.equal(await editor.evaluate(e => e.scrollWidth <= e.clientWidth), true);
    const post = page.waitForResponse(r => r.request().method() === 'POST' && new URL(r.url()).pathname.endsWith('/resolve-conflicts'), { timeout: 90000 });
    await save.click();
    const response = await post;
    assert.equal(response.status(), 200, (await response.text()).slice(0, 640));
    await expect(status).toContainText('No file conflicts found', { timeout: 25000 });
    await expect(page.getByText('Resolution saved to the source branch. The pull request is still open.')).toBeVisible();
    await page.reload();
    await expect(status).toContainText('No file conflicts found', { timeout: 25000 });
    await expect(open).toHaveCount(0);
    assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true);
    await session.close();
    console.log(`${width}px ${colorScheme}: signed in as Write collaborator; saved ${width === 390 ? 'edited text' : 'source text'}; refreshed open PR remained clean after reload.`);
  }
} finally {
  await browser.close();
}
