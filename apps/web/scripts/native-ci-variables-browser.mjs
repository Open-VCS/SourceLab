import assert from 'node:assert/strict';
import { chromium, expect } from '@playwright/test';

const [origin, repositoryId] = process.argv.slice(2);
const executablePath = process.env.VERSIONLAB_TEST_CHROMIUM;
const browser = await chromium.launch({ args: ['--no-sandbox'], ...(executablePath ? { executablePath } : {}) });
try {
  for (const [width, colorScheme] of [[1440, 'light'], [390, 'dark']]) {
    const page = await browser.newPage({ viewport: { width, height: 850 }, colorScheme });
    const login = await page.request.post(origin + '/api/v1/auth/login', {
      headers: { Origin: origin },
      data: { email: 'mirrorowner@example.test', password: 'disposable-strong-password' },
    });
    assert.equal(login.status(), 200);
    await page.goto(origin + '/mirrorowner/ci-variable-checkout/settings/variables');
    await expect(page.getByRole('heading', { name: 'CI/CD variables', level: 1 })).toBeVisible();
    const add = page.getByRole('button', { name: 'Add variable' });
    await add.click();
    const form = page.getByRole('form', { name: 'Add variable' });
    const key = `BROWSER_${width}`;
    const value = 'disposable-browser-file-value';
    await form.getByLabel('Key', { exact: true }).fill(key);
    await form.getByRole('combobox', { name: 'Type', exact: true }).selectOption('file');
    await form.getByRole('combobox', { name: 'Visibility', exact: true }).selectOption('masked_and_hidden');
    await form.getByLabel('Value', { exact: true }).fill(value);
    await form.getByLabel('Description (optional)', { exact: true }).fill('Browser test variable');
    await expect(form.getByRole('checkbox', { name: 'Protect variable' })).toBeChecked();
    await form.getByRole('button', { name: 'Save variable' }).click();
    await expect(page.getByRole('status').filter({ hasText: 'Variable saved.' })).toBeVisible();
    await expect(page.getByText('File · Masked and hidden · Protected').last()).toBeVisible();
    assert.equal(await page.evaluate(() => document.documentElement.scrollWidth), width);
    const list = await page.request.get(origin + `/api/v1/repos/${repositoryId}/ci-variables`);
    assert.equal(list.status(), 200);
    assert.equal((await list.json()).items.find((row) => row.key === key).value, undefined);
    await page.getByRole('button', { name: `Edit ${key}`, exact: true }).click();
    const editor = page.getByRole('form', { name: 'Edit variable' });
    await expect(editor.getByRole('combobox', { name: 'Visibility', exact: true })).toBeDisabled();
    await expect(editor.getByLabel('Value', { exact: true })).toHaveCount(0);
    await editor.getByRole('checkbox', { name: 'Replace value' }).check();
    await expect(editor.getByLabel('Value', { exact: true })).toHaveValue('');
    await editor.getByRole('button', { name: 'Cancel', exact: true }).click();
    await page.getByRole('button', { name: `Remove ${key}`, exact: true }).click();
    await page.getByRole('button', { name: `Delete ${key}`, exact: true }).click();
    await expect(page.getByRole('status').filter({ hasText: 'Variable deleted.' })).toBeVisible();
    console.log(`${width}px ${colorScheme}: settings rendered, File/Masked-and-hidden/Protect saved, value unrecoverable, edit and delete controls worked.`);
    await page.close();
  }
} finally {
  await browser.close();
}
