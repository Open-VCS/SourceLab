import { writeFile } from 'node:fs/promises';
import { chromium, expect } from '@playwright/test';

const [origin, repository, featureId, readyFile] = process.argv.slice(2);
const browser = await chromium.launch({ headless: true });
try {
  const views = await Promise.all([
    { width: 1440, colorScheme: 'light', branch: '', before: 'before.txt', after: 'after-main.txt', summary: 'Native main push' },
    { width: 390, colorScheme: 'dark', branch: featureId, before: 'feature-base.txt', after: 'after-feature.txt', summary: 'Native feature push' },
  ].map(async (view) => {
    const page = await browser.newPage({ viewport: { width: view.width, height: 840 }, colorScheme: view.colorScheme });
    const login = await page.request.post(new URL('/api/v1/auth/login', origin).href, {
      headers: { Origin: origin },
      data: { email: 'mirrorowner@example.test', password: 'disposable-strong-password' },
    });
    expect(login.status()).toBe(200);
    const url = new URL(`/${repository}`, origin);
    url.searchParams.set('path', 'src');
    if (view.branch) url.searchParams.set('branch', view.branch);
    await page.goto(url.href);
    await expect(page.getByRole('button', { name: view.before, exact: true })).toBeVisible();
    return { ...view, page, url };
  }));
  await writeFile(readyFile, 'ready', { mode: 0o600 });
  await Promise.all(views.map(async ({ page, width, colorScheme, url, after, summary }) => {
    await expect(page.getByRole('button', { name: after, exact: true })).toBeVisible({ timeout: 38_000 });
    await expect(page.getByText(summary, { exact: true }).first()).toBeVisible();
    await expect(page).toHaveURL(url.href);
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(width);
    console.log(`Native push appeared without reloading at ${width}px ${colorScheme}.`);
  }));
} finally {
  await browser.close();
}
