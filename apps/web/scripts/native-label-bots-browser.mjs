import { chromium, expect, request } from '@playwright/test';

const [origin, width, repository, slug, issue, label] = process.argv.slice(2);
const browser = await chromium.launch({
  headless: true,
  ...(process.env.SOURCELAB_TEST_CHROMIUM ? { executablePath: process.env.SOURCELAB_TEST_CHROMIUM } : {}),
});
const machine = await request.newContext({ baseURL: origin });
const repoPath = `/mirrorowner/${slug}`;
const settingsPath = `${repoPath}/settings/label-bots`;
const labelPath = `/api/v1/repos/${repository}/automation/issues/${issue}/labels/${label}`;

try {
  const page = await browser.newPage({
    baseURL: origin, viewport: { width: Number(width), height: 840 }, colorScheme: width === '390' ? 'dark' : 'light',
  });
  const login = await page.request.post('/api/v1/auth/login', {
    headers: { Origin: origin }, data: { email: 'mirrorowner@example.test', password: 'disposable-strong-password' },
  });
  expect(login.status()).toBe(200);
  await page.goto(settingsPath);
  await expect(page.getByRole('heading', { name: 'Label bots', exact: true })).toBeVisible();
  await expect(page.getByText('No label bots have been issued.', { exact: true })).toBeVisible();
  await page.getByRole('textbox', { name: 'Bot name' }).fill('triage-bot');
  await page.getByRole('combobox', { name: 'Allowed label' }).selectOption({ label: 'triaged' });
  await page.getByRole('button', { name: 'Create label bot', exact: true }).click();
  const shown = page.getByRole('textbox', { name: 'Label bot key', exact: true });
  await expect(shown).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(Number(width));
  const key = await shown.inputValue();
  expect(key.startsWith('sl_issue_bot_')).toBe(true);
  const apply = () => machine.put(labelPath, { headers: { Authorization: `Bearer ${key}` } });
  await page.getByRole('button', { name: 'Hide key', exact: true }).click();
  await expect(shown).toHaveCount(0);
  for (let attempt = 0; attempt < 2; attempt += 1) {
    const result = await apply();
    expect(result.status()).toBe(204);
    expect(await result.text()).toBe('');
  }
  expect((await machine.get('/api/v1/auth/me', { headers: { Authorization: `Bearer ${key}` } })).status()).toBe(401);

  await page.goto(`${repoPath}/issues/${issue}`);
  await expect(page.getByRole('heading', { name: 'Triage the native issue' })).toBeVisible();
  await expect(page.getByText('triaged', { exact: true })).toBeVisible();
  await expect(page.getByText('manual label', { exact: true })).toBeVisible();
  await page.goto(`${repoPath}/audit-log`);
  const recorded = page.getByRole('listitem').filter({ hasText: 'Added an issue label by automation' });
  await expect(recorded).toHaveCount(1);
  await expect(recorded.getByText('Bot: triage-bot', { exact: true })).toBeVisible();
  await expect(recorded).toContainText(issue);
  await expect(recorded).toContainText(label);

  await page.goto(settingsPath);
  await expect(shown).toHaveCount(0);
  const revoke = page.getByRole('button', { name: 'Revoke triage-bot', exact: true });
  await revoke.click();
  const dialog = page.getByRole('dialog', { name: 'Revoke triage-bot?' });
  await expect(dialog).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(dialog).not.toBeVisible();
  await expect(revoke).toBeFocused();
  await revoke.click();
  await dialog.getByRole('button', { name: 'Revoke label bot' }).click();
  await expect(page.getByText('Label bot revoked.', { exact: true })).toBeVisible();
  expect((await apply()).status()).toBe(401);
  await page.goto(`${repoPath}/issues/${issue}`);
  await expect(page.getByText('triaged', { exact: true })).toBeVisible();
  await expect(page.getByText('manual label', { exact: true })).toBeVisible();
  console.log(`Real SourceLab issue labels, bot attribution, one-time key and revocation verified at ${width}px.`);
} finally {
  await machine.dispose();
  await browser.close();
}
