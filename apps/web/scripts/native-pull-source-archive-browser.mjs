import assert from 'node:assert/strict';
import { chromium, expect } from '@playwright/test';

// Run from TestOfficialMergedPullSourceArchiveAvailability against disposable stock Lore.
const [origin, livePull, archivedPull, archivedMirror, repo, branch, revision] = process.argv.slice(2);
const executablePath = process.env.SOURCELAB_TEST_CHROMIUM;
const browser = await chromium.launch({ executablePath, args: ['--no-sandbox', '--disable-dev-shm-usage', '--mute-audio'] });
try {
  for (const [width, colorScheme] of [[1440, 'light'], [390, 'dark']]) {
    const page = await browser.newPage({ viewport: { width, height: 850 }, colorScheme });
    const errors = [];
    page.on('pageerror', (error) => errors.push(error.message));
    const merge = page.getByRole('region', { name: 'Merge', exact: true });
    const deleteSource = merge.getByRole('button', { name: 'Delete source branch', exact: true });
    for (const [api, eligible] of [[archivedPull, false], [archivedMirror, false], [livePull, true]]) {
      const detail = page.waitForResponse((response) => new URL(response.url()).pathname === api);
      await page.goto(`${origin}/dashboard/pulls/${api.split('/').at(-1)}`);
      const response = await detail;
      assert.equal(response.status(), 200);
      assert.equal((await response.json()).can_delete_source_branch, eligible);
      await expect(merge.getByText('This pull request was merged into')).toBeVisible();
      if (eligible) await expect(deleteSource).toBeVisible();
      else await expect(deleteSource).toHaveCount(0);
    }
    await deleteSource.click();
    const dialog = page.getByRole('dialog', { name: 'Delete source branch?', exact: true });
    await expect(dialog).toBeVisible();
    await expect(dialog.getByRole('button', { name: 'Cancel' })).toBeFocused();
    if (width === 390) {
      // Another administrator archives this exact Lore branch while the dialog is open.
      const archive = `${origin}/api/v1/repos/${repo}/branches/${branch}/archive`;
      const external = await page.request.post(archive, { data: { revision } });
      assert.equal(external.status(), 204, await external.text());
      const retry = page.waitForResponse((response) => response.url() === archive && response.request().method() === 'POST');
      await dialog.getByRole('button', { name: 'Delete branch', exact: true }).click();
      assert.equal((await retry).status(), 204);
      await expect(deleteSource).toHaveCount(0);
      await expect(dialog).toHaveCount(0);
      const updated = await page.request.get(origin + livePull);
      assert.equal(updated.status(), 200);
      assert.equal((await updated.json()).can_delete_source_branch, false);
    } else {
      await dialog.getByRole('button', { name: 'Cancel' }).click();
      await expect(dialog).toHaveCount(0);
      await expect(deleteSource).toBeVisible();
    }
    assert.deepEqual(errors, []);
    await page.close();
    console.log(`Merged source archive browser workflow passed at ${width}px`);
  }
} finally {
  await browser.close();
}
