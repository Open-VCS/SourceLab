import assert from 'node:assert/strict';
import { chromium, expect } from '@playwright/test';

const [baseURL, repoName, desktop, mobile] = process.argv.slice(2);
const browser = await chromium.launch({
  ...(process.env.SOURCELAB_TEST_CHROMIUM ? { executablePath: process.env.SOURCELAB_TEST_CHROMIUM } : {}),
  args: ['--no-sandbox'],
});

try {
  for (const [width, colorScheme, pull] of [[1440, 'light', desktop], [390, 'dark', mobile]]) {
    const session = await browser.newContext({ baseURL, colorScheme, hasTouch: width === 390, viewport: { width, height: 900 } });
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
    // A real native preview can outlast the short DOM rendering assertion.
    // Wait for this PR's checked, pinned response, not for a fixed sleep.
    const [preview] = await Promise.all([
      page.waitForResponse(r => r.request().method() === 'GET' && new URL(r.url()).pathname.endsWith(`/pulls/${pull}/resolve-conflicts`), { timeout: 30000 }),
      open.click(),
    ]);
    assert.equal(preview.status(), 200, (await preview.text()).slice(0, 640));
    const editor = page.getByRole('dialog', { name: 'Resolve conflicts' });
    await expect(editor.getByRole('button', { name: 'Accept source for conflict 1' })).toContainText('src10');
    await expect(editor.getByRole('button', { name: 'Accept target for conflict 1' })).toContainText('tgt10');
    const save = editor.getByRole('button', { name: 'Save resolutions' });
    await expect(save).toBeDisabled();
    const output = editor.getByRole('region', {name: /(?:Result preview|Resolved content) for conflict\.go/});
    await expect(output).toContainText(/<<<<<<< Source [^\n]*\nconst line10 = "src10"\n======= [^\n]*\nconst line10 = "tgt10"\n>>>>>>> Target /);
    for (const side of ['source', 'target']) {
      const alternative = editor.getByRole('button', { name: `Accept ${side} for conflict 1` });
      await expect(alternative.locator('.hljs-keyword')).toHaveText('const');
      await expect(alternative.locator('.hljs-string')).toHaveText(side === 'source' ? '"src10"' : '"tgt10"');
    }
    await expect(output.locator('.hljs-keyword').first()).toHaveText('const');
    const workspace = editor.getByRole('group', {name:'Merge workspace'});
    const sourcePane = workspace.getByRole('region', {name:'Source',exact:true});
    const targetPane = workspace.getByRole('region', {name:'Target',exact:true});
    await expect(workspace).toBeVisible();
    await expect(sourcePane.getByRole('button',{name:'Accept source for conflict 1'}).locator('.number')).toHaveText('10');
    await expect(targetPane.getByRole('button',{name:'Accept target for conflict 1'}).locator('.number')).toHaveText('10');
    await expect(workspace.locator('.links svg')).toBeVisible({visible:width === 1440});
    if (process.env.SOURCELAB_CONFLICT_SCREENSHOTS) {
      await page.screenshot({path:`${process.env.SOURCELAB_CONFLICT_SCREENSHOTS}/native-meld-${width}.png`});
    }
    // Different pinned parents: the unrelated source edit is ONLY on its side.
    await sourcePane.evaluate(p => {p.scrollTop = 0;});
    await expect(sourcePane).toContainText('src2');
    await expect(targetPane).not.toContainText('src2');
    // Explicit navigation brings even a virtualized hunk back into reach.
    await editor.getByRole('button', { name: 'Next conflict' }).click();
    await editor.getByRole('button', { name: 'Previous conflict' }).click();
    const sourceChoice = editor.getByRole('button', { name: 'Accept source for conflict 1' });
    if (width === 390) await sourceChoice.tap(); else await sourceChoice.click();
    await expect(save).toBeDisabled();
    await editor.getByRole('button', { name: 'Next conflict' }).click();
    await expect(editor.getByRole('button', { name: 'Accept source for conflict 2' })).toContainText('src24');
    const targetChoice = editor.getByRole('button', { name: 'Accept target for conflict 2' });
    if (width === 390) await targetChoice.tap(); else {
      await targetChoice.focus();
      await page.keyboard.press('Enter');
    }
    const expected = Array.from({length:34}, (_,i) => {
      const n = i + 1;
      const value = {2:'src2',10:'src10',24:'tgt24',33:'tgt33'}[n] ?? 'base';
      return `const line${n} = "${value}"\n`;
    }).join('');
    await expect.poll(() => output.textContent()).toBe(expected);
    if (width === 390) {
      await editor.getByRole('button', {name: 'Edit entire result'}).click();
      const input = editor.getByRole('textbox', { name: /for conflict\.go/ });
      await input.fill('package result\n\nconst resolution = "mobile"\n');
      await editor.getByRole('button', { name: 'Preview edited result' }).click();
      await expect(output.locator('.hljs-keyword').first()).toHaveText('package');
      await expect(output.locator('.hljs-string')).toHaveText('"mobile"');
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
