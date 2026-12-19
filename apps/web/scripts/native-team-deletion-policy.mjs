import { join } from 'node:path';
import { chromium, expect } from '@playwright/test';

const [baseURL, width, team, repo, slug] = process.argv.slice(2);
const browser = await chromium.launch({
  ...(process.env.SOURCELAB_TEST_CHROMIUM ? { executablePath: process.env.SOURCELAB_TEST_CHROMIUM } : {}),
});
try {
  const page = await browser.newPage({ baseURL, viewport: { width: Number(width), height: 900 }, colorScheme: width === '390' ? 'dark' : 'light' });
  const login = await page.request.post('/api/v1/auth/login', { headers: { Origin: baseURL },
    data: { email: 'mirrorowner@example.test', password: 'disposable-strong-password' } });
  expect(login.status()).toBe(200);
  const teamURL = `/dashboard/directory?view=team&id=${team}`;
  const settings = `/mirrorowner/${slug}/settings/repository`;
  async function choose(value) {
    await page.goto(teamURL);
    await page.getByRole('button', { name: 'Deletion policy', exact: true }).click();
    const select = page.getByRole('combobox', { name: 'Managed deletion policy' });
    await select.selectOption(value);
    await page.getByRole('button', { name: 'Save managed deletion policy' }).click();
    await expect(page.getByText('Team managed deletion policy saved.')).toBeVisible();
    await expect(page.getByText(`Effective team policy: ${value === 'paused' ? 'paused' : 'open'}.`)).toBeVisible();
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
  }
  await choose('paused');
  await page.goto(settings);
  const del = page.getByRole('button', { name: 'Delete repository', exact: true });
  await expect(del).toBeDisabled();
  await expect(page.getByText('Team policy pauses repository deletion through SourceLab. You can still archive this repository.')).toBeVisible();
  await expect(page.getByRole('button', { name: 'Archive', exact: true })).toBeEnabled();
  if (process.env.SOURCELAB_TEST_SCREENSHOT_DIR) {
    await del.scrollIntoViewIfNeeded();
    await page.screenshot({ path: join(process.env.SOURCELAB_TEST_SCREENSHOT_DIR, `team-deletion-${width}.png`) });
  }
  const csrf = (await page.context().cookies(baseURL)).find(cookie => cookie.name === 'sourcelab_csrf');
  expect(csrf).toBeDefined();
  const blocked = await page.request.delete(`/api/v1/repos/${repo}`, { headers: { Origin: baseURL, 'X-CSRF-Token': csrf.value }, data: { confirm: slug } });
  expect(blocked.status()).toBe(403);
  expect((await blocked.json()).error).toContain('Team policy');
  await choose('inherit');
  await page.goto(settings);
  await expect(del).toBeEnabled();
  await del.click();
  const dialog = page.getByRole('dialog', { name: `Delete ${slug}?` });
  const confirm = dialog.getByRole('button', { name: 'Permanently delete' });
  await expect(confirm).toBeDisabled();
  await dialog.getByRole('textbox', { name: 'Repository name' }).fill(slug);
  const [result] = await Promise.all([page.waitForResponse(res => res.request().method() === 'DELETE' && res.url().endsWith(`/api/v1/repos/${repo}`)), confirm.click()]);
  expect(result.status()).toBe(204);
  expect((await page.request.get(`/api/v1/repos/${repo}/settings`)).status()).toBe(404);
  console.log(`${width}px: saved Team pause; real repository showed disabled deletion and enabled archive; direct DELETE denied. Reset restored exact-name confirmation; native deletion completed.`);
} finally {
  await browser.close();
}
