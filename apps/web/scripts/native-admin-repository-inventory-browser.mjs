import assert from 'node:assert/strict';
import { chromium, expect as baseExpect } from '@playwright/test';

const [origin, repo, teamID] = process.argv.slice(2);
const inventoryURL = `${origin}/admin/repositories`;
const scopedInventoryURL = `${inventoryURL}?${new URLSearchParams({ team_id: teamID })}`;
const expect = baseExpect.configure({ timeout: 12_000 });
const browser = await chromium.launch({ args: ['--no-sandbox'],
  ...(process.env.SOURCELAB_TEST_CHROMIUM ? { executablePath: process.env.SOURCELAB_TEST_CHROMIUM } : {}),
});
try {
  for (const [width, colorScheme] of [[1440, 'light'], [390, 'dark']]) {
    const page = await browser.newPage({ viewport: { width, height: 860 }, colorScheme });
    const auth = await page.request.post(`${origin}/api/v1/auth/login`, {
      headers: { Origin: origin },
      data: { email: 'inventory-admin@fixture.test', password: 'long-fixture-password' },
    });
    assert.equal(auth.status(), 200, await auth.text());
    await page.goto(`${origin}/admin/teams`);
    await page.getByRole('link', { name: 'View repositories for Tools (tools)' }).click();
    await expect(page).toHaveURL(scopedInventoryURL);
    await expect(page.getByRole('heading', { name: 'private_engine', exact: true })).toBeVisible();
    await expect(page.getByRole('heading', { name: 'private-other', exact: true })).toHaveCount(0);
    await expect(page.getByRole('heading', { name: 'Repositories', exact: true })).toBeVisible();
    await page.getByLabel('Visibility').selectOption('private');
    await page.getByRole('searchbox', { name: 'Find a repository' }).fill('private_');
    await page.getByRole('button', { name: 'Filter repositories' }).click();
    await expect(page.getByRole('heading', { name: 'private_engine', exact: true })).toBeVisible();
    await expect(page.getByRole('heading', { name: 'private-other', exact: true })).toHaveCount(0);
    const archive = page.getByRole('button', { name: 'Archive private_engine', exact: true });
    await archive.click();
    await expect(page.getByText(/removes its team repository grants/)).toBeVisible();
    await expect(page.getByRole('button', { name: 'Cancel', exact: true })).toBeFocused();
    await page.getByRole('button', { name: 'Cancel', exact: true }).click();
    await expect(archive).toBeFocused();
    await archive.click();
    await page.getByRole('button', { name: 'Archive repository', exact: true }).click();
    await expect(page.getByText('private_engine archived.', { exact: true })).toBeVisible();
    await page.reload();
    await expect(page).toHaveURL(scopedInventoryURL);
    await expect(page.getByRole('button', { name: 'Unarchive private_engine', exact: true })).toBeVisible();
    assert.equal((await page.request.get(`${origin}/api/v1/repos/${repo}/readme`)).status(), 404);
    await page.getByRole('button', { name: 'Unarchive private_engine', exact: true }).click();
    await page.getByRole('button', { name: 'Unarchive repository', exact: true }).click();
    await expect(page.getByText('private_engine unarchived.', { exact: true })).toBeVisible();
    assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true);
    await page.getByRole('link', { name: 'Clear Team filter' }).click();
    await expect(page).toHaveURL(inventoryURL);
    await page.getByRole('searchbox', { name: 'Find a repository' }).fill('private');
    await page.getByRole('button', { name: 'Filter repositories' }).click();
    await expect(page.getByRole('heading', { name: 'private-other', exact: true })).toBeVisible();
    await page.close();
    console.log(`SourceLab instance admin private archive and restore verified at ${width}px ${colorScheme}`);
  }
  const other = await browser.newPage();
  assert.equal((await other.request.post(`${origin}/api/v1/auth/login`, {
    headers: { Origin: origin },
    data: { email: 'inventory-owner@fixture.test', password: 'long-fixture-password' },
  })).status(), 200);
  await other.goto(inventoryURL);
  await expect(other.getByText('Only an instance administrator can manage this inventory.')).toBeVisible();
  assert.equal((await other.request.get(`${origin}/api/v1/admin/repositories`)).status(), 403);
  await other.close();
} finally {
  await browser.close();
}
