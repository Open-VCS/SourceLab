import { writeFile } from 'node:fs/promises';
import { chromium, expect } from '@playwright/test';

const [origin, repository, featureId, readyFile, mode] = process.argv.slice(2);
const browser = await chromium.launch({
  headless: true,
  ...(process.env.SOURCELAB_TEST_CHROMIUM ? { executablePath: process.env.SOURCELAB_TEST_CHROMIUM } : {}),
});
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
    let catalogChecks = 0;
    page.on('request', request => {
      if (new URL(request.url()).pathname.endsWith('/branch-catalog')) catalogChecks++;
    });
    const watch = request => new URL(request.url()).pathname.endsWith('/updates');
    // Attach before navigation; the native fixture cannot push until both
    // browsers actually subscribe to their own visible branch.
    const watching = mode === 'push' ? page.waitForRequest(watch, { timeout: 18_000 }) : undefined;
    const hinted = mode === 'push' ? page.waitForResponse(response => watch(response.request()) && response.status() === 200, { timeout: 32_000 }) : undefined;
    await page.goto(url.href);
    const timeOrigin = await page.evaluate(() => performance.timeOrigin);

    await expect(page.getByRole('button', { name: view.before, exact: true })).toBeVisible();
    const subscription = await watching;
    const nativeBranch = subscription ? new URL(subscription.url()).pathname.split('/').at(-2) : undefined;
    if (view.branch && nativeBranch) expect(nativeBranch).toBe(view.branch);
    return { ...view, page, url, hinted, nativeBranch, timeOrigin, catalogs: () => catalogChecks, baseline: catalogChecks };
  }));
  await writeFile(readyFile, 'ready', { mode: 0o600 });
  await Promise.all(views.map(async ({ page, width, colorScheme, url, after, summary, hinted, nativeBranch, timeOrigin, catalogs, baseline }) => {
    if (hinted) {
      const hint = await hinted;
      expect(hint.headers()['cache-control']).toBe('private, no-store');
      const { branch, cursor } = await hint.json();
      expect(branch.id).toBe(nativeBranch);
      expect(branch.revision).toMatch(/^[a-f0-9]{64}$/i);
      expect(cursor).toMatch(/^[a-f0-9-]{36}$/i);
      const history = page.getByRole('link', { name: branch.revision.slice(0, 8), exact: true });
      await expect(history).toBeVisible();
      expect(catalogs(), 'live content must advance before another fallback catalog read').toBe(baseline);
    }
    await expect(page.getByRole('button', { name: after, exact: true })).toBeVisible({ timeout: 38_000 });
    await expect(page.getByText(summary, { exact: true }).first()).toBeVisible();
    await expect(page).toHaveURL(url.href);
    expect(await page.evaluate(() => performance.timeOrigin)).toBe(timeOrigin);
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(width);
    console.log(`Native push appeared ${hinted ? 'through the verified branch signal before fallback' : 'without reloading'} at ${width}px ${colorScheme}.`);
  }));
} finally {
  await browser.close();
}
