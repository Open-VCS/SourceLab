import assert from 'node:assert/strict';
import { chromium, expect } from '@playwright/test';

const [origin, pullID] = process.argv.slice(2);
const browser = await chromium.launch({ args: ['--no-sandbox'] });
try {
  for (const [width, colorScheme] of [[1440, 'light'], [390, 'dark']]) {
    const page = await browser.newPage({ viewport: { width, height: 850 }, colorScheme });
    try {
      await page.goto(`${origin}/owner/native-merge/pulls/${pullID}`);
      const discussion = page.getByRole('region', { name: 'Discussion', exact: true });
      const approval = discussion.getByRole('button', { name: 'Approve prepared merge as Code Owner' });
      await expect(approval).toBeVisible();
      await expect(discussion.getByRole('button', { name: 'Request changes' })).toHaveCount(0);
      assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true);
      if (width === 390) {
        const pending = page.waitForResponse((r) => r.url().endsWith('/prepared-code-owner-approval'));
        await approval.click();
        assert.equal((await pending).status(), 204);
        await expect(discussion.getByText('Approval submitted for the prepared merge.')).toBeVisible();
        await expect(approval).toHaveCount(0);
      }
      console.log(`Prepared Code Owner recovery verified at ${width}px.`);
    } finally {
      await page.close();
    }
  }
} finally {
  await browser.close();
}
