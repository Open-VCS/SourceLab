import assert from 'node:assert/strict';
import { chromium, expect } from '@playwright/test';

const [origin, pullID, mode] = process.argv.slice(2);
const browser = await chromium.launch({ executablePath: process.env.SOURCELAB_TEST_CHROMIUM, args: ['--no-sandbox'] });
try {
  for (const [width, colorScheme] of [[1440, 'light'], [390, 'dark']]) {
    const page = await browser.newPage({ viewport: { width, height: 850 }, colorScheme });
    try {
      const nextDiscussion = () => page.waitForResponse((r) => new URL(r.url()).pathname.endsWith('/discussion') && r.request().method() === 'GET');
      const result = nextDiscussion();
      await page.goto(`${origin}/owner/native-merge/pulls/${pullID}`);
      const discussion = page.getByRole('region', { name: 'Discussion', exact: true });
      const approval = discussion.getByRole('button', { name: 'Approve prepared merge as Code Owner' });
      const response = await result;
      assert.equal(response.status(), 200);
      let metadata = await response.json();
      if (width === 1440 && mode !== 'non-owner') {
        assert.equal(metadata.prepared_owner_unavailable, true, 'one native eligibility read was deliberately made unavailable');
      }
      if (metadata.prepared_owner_unavailable) {
        await expect(discussion.getByText('Code Owner eligibility could not be verified for this prepared merge.')).toBeVisible();
        await expect(approval).toHaveCount(0);
        const responseAfterRetry = nextDiscussion();
        await discussion.getByRole('button', { name: 'Check again', exact: true }).click();
        const retry = await responseAfterRetry;
        assert.equal(retry.status(), 200);
        metadata = await retry.json();
        assert.equal(Boolean(metadata.prepared_owner_unavailable), false, 'eligibility retry must use real native evidence');
      }
      assert.equal(Boolean(metadata.prepared_owner_approval), mode !== 'non-owner');
      await expect(discussion.getByRole('list', { name: 'Current review decisions' })).toBeVisible();
      if (mode === 'non-owner') {
        await expect(approval).toHaveCount(0);
        console.log(`Non-Code-Owner can read the discussion without a false approval action at ${width}px.`);
        continue;
      }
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
