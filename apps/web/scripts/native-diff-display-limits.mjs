import assert from 'node:assert/strict';
import { chromium, expect } from '@playwright/test';

const [origin, repository, repoID, pullID, base, head] = process.argv.slice(2);
const browser = await chromium.launch({
  ...(process.env.VERSIONLAB_TEST_CHROMIUM ? { executablePath: process.env.VERSIONLAB_TEST_CHROMIUM } : {}),
  args: ['--no-sandbox'],
});
const fileNotice = 'Showing 3 of 4 changed files because of this instance’s web diff file limit.';
const byteNotice = 'Text patch omitted: this file exceeds the instance’s web diff patch size limit.';
const lineNotice = 'Text patch omitted: this file does not fit the instance’s web diff line limit.';
try {
  for (const [width, colorScheme] of [[1440, 'light'], [390, 'dark']]) {
    const session = await browser.newContext({ baseURL: origin, viewport: { width, height: 900 }, colorScheme });
    const auth = await session.request.post('/api/v1/auth/login', {
      headers: { Origin: origin },
      data: { email: 'diffowner@example.test', password: 'disposable-diff-limits-passphrase' },
    });
    assert.equal(auth.status(), 200);
    const page = await session.newPage();
    const limits = async (values) => {
      await page.goto('/admin/settings');
      await page.getByRole('searchbox', { name: 'Find a setting' }).fill('web diff');
      for (const [label, value] of Object.entries(values)) {
        await page.getByRole('textbox', { name: label, exact: true }).fill(value);
      }
      await page.getByRole('button', { name: 'Save changes', exact: true }).click();
      await expect(page.getByText('Configuration saved and applied.', { exact: true })).toBeVisible();
      await expect(page.getByRole('heading', { name: 'Instance restart required' })).toHaveCount(0);
    };
    const keys = [
      'Maximum web diff patch bytes per file',
      'Maximum files shown per web diff',
      'Maximum text patch lines per web diff',
    ];
    const comparePath = `/api/v1/repos/${repoID}/compare?base=${base}&head=${head}`;
    const readCompare = async () => {
      const response = await session.request.get(comparePath);
      assert.equal(response.status(), 200);
      return response.json();
    };
    const checkLimited = async () => {
      await expect(page.getByText(fileNotice, { exact: true })).toBeVisible();
      await expect(page.getByText(byteNotice, { exact: true }).first()).toBeVisible();
      await expect(page.getByText(lineNotice, { exact: true }).first()).toBeVisible();
      await expect(page.locator('.diff-file')).toHaveCount(3);
      await expect(page.locator('.diff-line')).toHaveCount(0);
    };
    const full = await readCompare();
    assert.equal(full.files.length, 4);
    await limits(Object.fromEntries(keys.map((key, index) => [key, ['500', '3', '1'][index]])));
    const limited = await readCompare();
    assert.equal(limited.files.length, 3);
    assert.equal(limited.files_omitted, 1);
    assert.equal(limited.files_changed, full.files_changed);
    assert.equal(limited.additions, full.additions);
    assert.equal(limited.deletions, full.deletions);
    assert.ok(limited.files.every((file) => file.patch === ''));
    assert.ok(limited.files.some((file) => file.patch_omitted === 'file_bytes'));
    assert.ok(limited.files.some((file) => file.patch_omitted === 'diff_lines'));

    const pins = new URLSearchParams({ mode: 'revisions', pinned: '1', base, head });
    await page.goto(`/${repository}/compare?${pins}`);
    await checkLimited();
    await page.goto(`/${repository}/pulls/${pullID}`);
    await page.getByRole('button', { name: 'Changes', exact: true }).click();
    await checkLimited();
    await expect(page.getByRole('button', { name: /^Comment on / })).toHaveCount(0);
    await page.goto(`/${repository}/commits/${head}`);
    await checkLimited();

    await limits(Object.fromEntries(keys.map((key) => [key, '0'])));
    assert.equal((await readCompare()).files.length, 4);
    await session.close();
    console.log(`Live web diff limits on Compare, pull request and commit verified at ${width}px ${colorScheme}.`);
  }
} finally {
  await browser.close();
}
