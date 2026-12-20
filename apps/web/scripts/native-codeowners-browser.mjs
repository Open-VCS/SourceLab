import assert from 'node:assert/strict';
import { chromium, expect } from '@playwright/test';

const [origin, pullID] = process.argv.slice(2);
const browser = await chromium.launch({
  executablePath: process.env.SOURCELAB_TEST_CHROMIUM,
  args: ['--no-sandbox', '--disable-dev-shm-usage', '--mute-audio'],
});
try {
  for (const [width, colorScheme] of [[1440, 'light'], [390, 'dark']]) {
    const page = await browser.newPage({ viewport: { width, height: 850 }, colorScheme });
    try {
      await page.goto(`${origin}/owner/native-merge/pulls/${pullID}`);
      const people = page.getByRole('region', { name: 'People', exact: true });
      const control = people.getByRole('button', { name: 'Find code owners', exact: true });
      const suggestions = people.getByRole('group', { name: 'Suggested Code Owners', exact: true });
      const engine = people.getByRole('button', { name: 'Remove outsider as reviewer', exact: true });
      const docs = people.getByRole('button', { name: 'Remove docs-reviewer as reviewer', exact: true });
      await expect(control).toBeVisible();
      const response = page.waitForResponse((res) => new URL(res.url()).pathname.endsWith('/people/code-owner-suggestions'));
      await control.click();
      const reviewed = await response;
      assert.equal(reviewed.status(), 200);
      const options = (await reviewed.json()).users;
      assert.deepEqual(options.map((owner) => owner.username), ['docs-reviewer', 'outsider']);
      await expect(suggestions.getByText('Select owners from the reviewed target revision to request reviews.')).toBeVisible();
      await expect(suggestions.getByRole('checkbox')).toHaveCount(2);
      await expect(engine).toHaveCount(0);
      await expect(docs).toHaveCount(0);
      const request = suggestions.getByRole('button', { name: 'Request selected reviews', exact: true });
      await expect(request).toBeDisabled();
      await suggestions.getByRole('checkbox', { name: 'outsider', exact: true }).check();
      await suggestions.getByRole('checkbox', { name: 'docs-reviewer', exact: true }).check();
      const assignment = page.waitForResponse((res) => res.request().method() === 'POST' && res.url().endsWith('/people/code-owner-requests'));
      await request.click();
      const created = await assignment;
      assert.equal(created.status(), 200);
      assert.deepEqual(await created.json(), { added: 2 });
      const input = created.request().postDataJSON();
      const pins = new URL(reviewed.url()).searchParams;
      assert.equal(input.base_revision, pins.get('base_revision'));
      assert.equal(input.head_revision, pins.get('head_revision'));
      assert.deepEqual(input.reviewer_ids.toSorted(), options.map((owner) => owner.id).toSorted());
      await expect(engine).toBeVisible();
      await expect(docs).toBeVisible();
      await expect(people.getByText('Requested 2 Code Owner reviews.')).toBeVisible();
      await expect(control).toBeFocused();

      const retry = await page.request.post(created.url(), { data: input });
      assert.equal(retry.status(), 200);
      assert.deepEqual(await retry.json(), { added: 0 });
      await control.click();
      await expect(people.getByText(/No new eligible Code Owners were found/)).toBeVisible();
      assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true);
      await engine.click();
      await expect(engine).toHaveCount(0);
      await docs.click();
      await expect(docs).toHaveCount(0);
      console.log(`Code Owner review routing for two groups: ${width}px ${colorScheme} passed`);
    } finally {
      await page.close();
    }
  }
} finally {
  await browser.close();
}
