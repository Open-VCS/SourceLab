import assert from 'node:assert/strict';
import { chromium, expect as baseExpect } from '@playwright/test';

const [origin, privateRepository] = process.argv.slice(2);
const expect = baseExpect.configure({ timeout: 12_000 });
const browser = await chromium.launch({ args: ['--no-sandbox'],
  ...(process.env.SOURCELAB_TEST_CHROMIUM ? { executablePath: process.env.SOURCELAB_TEST_CHROMIUM } : {}),
});
try {
  for (const [width, colorScheme] of [[1440, 'light'], [390, 'dark']]) {
    const member = await browser.newPage({
      viewport: { width, height: 900 }, colorScheme, extraHTTPHeaders: { 'X-Fixture-Actor': 'owner' },
    });
    const publicOnly = await browser.newPage({ viewport: { width, height: 900 }, colorScheme });
    if (width === 1440) {
      await member.goto(origin + '/empty-org');
      await expect(member.getByText('Create a project before adding repositories to this organisation.')).toBeVisible();
      await member.getByRole('button', { name: 'New project', exact: true }).click();
      await member.getByLabel('Project name').fill('Profile Workspace');
      await member.getByRole('button', { name: 'Create project', exact: true }).click();
      const next = member.getByRole('link', { name: 'New repository', exact: true });
      await expect(next).toBeVisible();
      const project = new URL(await next.getAttribute('href'), origin).searchParams.get('project');
      assert.ok(project);
      await next.click();
      await expect(member.getByLabel('Project *')).toHaveValue(project);
    }
    await member.goto(origin + '/test-org');
    await expect(member.getByRole('heading', { name: 'Test Org', exact: true })).toBeVisible();
    await expect(member.getByRole('heading', { name: 'Members-only release notes' })).toBeVisible();
    await expect(member.getByRole('link', { name: 'internal-game' })).toBeVisible();
    await expect(member.getByRole('link', { name: '.sourcelab-private' })).toHaveAttribute('href', '/test-org/.sourcelab-private');
    await expect(member.getByRole('link', { name: 'Your work' })).toHaveCount(0);
    await expect(member.getByRole('button', { name: 'Members' })).toBeVisible();
    assert.equal(await member.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true);
    await member.getByRole('navigation', { name: 'Organisation view' }).getByRole('link', { name: 'Public', exact: true }).click();
    await expect(member.getByRole('heading', { name: 'Public project showcase' })).toBeVisible();
    await expect(member.getByRole('heading', { name: 'Members-only release notes' })).toHaveCount(0);
    await expect(member.getByRole('link', { name: 'internal-game' })).toHaveCount(0);
    await expect(member.getByRole('button', { name: 'Members' })).toHaveCount(0);
    await member.getByRole('navigation', { name: 'Organisation view' }).getByRole('link', { name: 'Member', exact: true }).click();
    await expect(member.getByRole('heading', { name: 'Members-only release notes' })).toBeVisible();
    const reads = [];
    publicOnly.on('request', (req) => {
      if (req.url().endsWith('/readme')) reads.push(req.url());
    });
    await publicOnly.goto(origin + '/test-org');
    await expect(publicOnly.getByRole('heading', { name: 'Public project showcase' })).toBeVisible();
    await expect(publicOnly.getByRole('link', { name: 'visible-app' })).toHaveAttribute('href', '/owner/visible-app');
    await expect(publicOnly.getByRole('heading', { name: 'Members-only release notes' })).toHaveCount(0);
    await expect(publicOnly.getByRole('navigation', { name: 'Organisation view' })).toHaveCount(0);
    assert.equal(reads.some((entry) => entry.includes(privateRepository)), false);
    assert.equal(await publicOnly.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true);
    console.log(`stock Lore: member and visitor use different real READMEs at ${width}px ${colorScheme}`);
    await member.close();
    await publicOnly.close();
  }
} finally {
  await browser.close();
}
