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
    await expect(editor.getByRole('button', { name: 'Accept source for conflict 1' })).toContainText('src10');
    await expect(editor.getByRole('button', { name: 'Accept target for conflict 1' })).toContainText('tgt10');
    const save = editor.getByRole('button', { name: 'Save resolutions' });
    await expect(save).toBeDisabled();
    const output = editor.getByRole('textbox', {name: /(?:Result preview|Resolved content) for conflict\.txt/});
    await expect(output).toHaveValue(/<<<<<<< Source .*\nsrc10\n======= .*\ntgt10\n>>>>>>> Target /);
    await editor.getByRole('button', { name: 'Accept source for conflict 1' }).click();
    await expect(save).toBeDisabled();
    await editor.getByRole('button', { name: 'Next conflict' }).click();
    await expect(editor.getByRole('button', { name: 'Accept source for conflict 2' })).toContainText('src24');
    await editor.getByRole('button', { name: 'Accept target for conflict 2' }).click();
    const expected = Array.from({length:34}, (_,i) => {
      const n = i + 1;
      return ({2:'src2',10:'src10',24:'tgt24',33:'tgt33'}[n] ?? `line${n}`) + '\n';
    }).join('');
    await expect(output).toHaveValue(expected);
    if (width === 390) {
      await editor.getByRole('button', {name: 'Edit entire result'}).click();
      await output.fill('Custom mobile resolution\n');
    }
    await editor.getByRole('button', {name: 'Mark file resolved'}).click();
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
    console.log(`${width}px ${colorScheme}: signed in as Write collaborator; saved ${width === 390 ? 'edited text' : 'mixed hunks and both clean changes'}; refreshed open PR remained clean after reload.`);
  }
} finally {
  await browser.close();
}
