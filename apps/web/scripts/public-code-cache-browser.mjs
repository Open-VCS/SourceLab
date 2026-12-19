import { chromium, expect } from '@playwright/test';

const [origin, repository, repoId, branch, revision] = process.argv.slice(2);
const browser = await chromium.launch({
  headless: true,
  ...(process.env.SOURCELAB_TEST_CHROMIUM ? { executablePath: process.env.SOURCELAB_TEST_CHROMIUM } : {}),
});
try {
  // Guest is deliberately the first actual Code viewer on this instance.
  for (const [width, authenticated] of [[1440, false], [390, true]]) {
    const page = await browser.newPage({ viewport: { width, height: 850 } });
    if (authenticated) {
      const result = await page.request.post(new URL('/api/v1/auth/login', origin).href, {
        headers: { Origin: origin },
        data: { email: 'mirrorowner@example.test', password: 'disposable-strong-password' },
      });
      expect(result.status()).toBe(200);
    }
    const url = new URL(`/${repository}`, origin);
    const tree = page.waitForResponse(response => {
      const request = new URL(response.url());
      return request.pathname === `/api/v1/repos/${repoId}/tree` &&
        ['default', branch].includes(request.searchParams.get('code_branch')) &&
        response.status() === 200;
    });
    await page.goto(url.href);
    await expect(page.getByRole('button', { name: 'after-b.txt', exact: true })).toBeVisible();
    const response = await tree;
    const root = await response.json();
    expect(root.verified_revision ?? root.revision).toBe(revision);
    expect(root.entries).toContainEqual({ path: 'after-b.txt', kind: 'file' });
    await expect(page.getByText('Initial version', { exact: true })).toBeVisible();
    await expect(page.getByRole('link', { name: revision.slice(0, 8), exact: true })).toBeVisible();
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(width);
    await page.getByRole('button', { name: 'after-b.txt', exact: true }).click();
    await expect(page.getByRole('heading', { name: 'after-b.txt', exact: true })).toBeVisible();
    await expect(page.getByText('Authoritative native revision B', { exact: true })).toBeVisible();
    await page.close();
    console.log(`${authenticated ? 'Signed-in' : 'Anonymous first visitor'} received exact pushed tree, history, README and opened file at ${width}px.`);
  }
} finally {
  await browser.close();
}
