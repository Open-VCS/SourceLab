import assert from 'node:assert/strict';
import { chromium, expect } from '@playwright/test';

const [origin, team, project] = process.argv.slice(2);
const password = 'disposable-creation-policy-passphrase';
const browser = await chromium.launch({
  ...(process.env.SOURCELAB_TEST_CHROMIUM ? { executablePath: process.env.SOURCELAB_TEST_CHROMIUM } : {}),
  args: ['--no-sandbox'],
});
try {
  for (const [width, colorScheme] of [[1440, 'light'], [390, 'dark']]) {
    const admin = await browser.newContext({ baseURL: origin, viewport: { width, height: 900 }, colorScheme });
    const member = await browser.newContext({ baseURL: origin, viewport: { width, height: 900 }, colorScheme });
    for (const [context, name] of [[admin, 'creation-admin'], [member, 'creation-member']]) {
      const res = await context.request.post('/api/v1/auth/login', {
        headers: { Origin: origin },
        data: { email: `${name}@example.test`, password },
      });
      assert.equal(res.status(), 200);
    }
    const settings = await admin.newPage();
    await settings.goto('/admin/settings');
    await expect(settings.getByRole('heading', { name: 'Server settings' })).toBeVisible();
    const section = async (key) => {
      if (width === 390) await settings.getByRole('combobox', { name: 'Configuration section' }).selectOption(key === 'Teams' ? 'teams' : key.toLowerCase());
      else await settings.getByRole('button', { name: new RegExp(`^${key}\\b`) }).click();
    };
    async function change(enabled) {
      for (const [group, label] of [['Repositories','Allow users to create repositories'], ['Teams','Allow users to create access groups']]) {
        await section(group);
        const control = settings.getByRole('checkbox', { name: label });
        await expect(control).toBeEnabled();
        await control.setChecked(enabled);
      }
      await settings.getByRole('button', { name: 'Save changes' }).click();
      await expect(settings.getByText('Configuration saved and applied.')).toBeVisible();
      await expect(settings.getByRole('heading', { name: 'Instance restart required' })).toHaveCount(0);
    }

    await change(false);
    const page = await member.newPage();
    const repositoryPath = `/repositories/new?project=${project}`;
    await page.goto(repositoryPath);
    await expect(page.getByText('Only instance administrators can create repositories on this instance.')).toBeVisible();
    await expect(page.getByRole('button', { name: 'Create repository', exact: true })).toHaveCount(0);
    await page.getByRole('button', { name: 'Create', exact: true }).click();
    await expect(page.getByRole('menuitem', { name: 'New repository' })).toHaveCount(0);
    await expect(page.getByRole('menuitem', { name: 'New access group' })).toHaveCount(0);
    const teamPath = `/dashboard/directory?view=team&id=${team}`;
    await page.goto(teamPath);
    await page.getByRole('button', { name: 'Access groups', exact: true }).click();
    await expect(page.getByText('Only instance administrators can create access groups on this instance.', { exact: false })).toBeVisible();
    await expect(page.getByRole('button', { name: 'New access group' })).toHaveCount(0);
    await expect(page.getByText('Existing-team', { exact: true })).toBeVisible();
    assert.equal(await page.evaluate(() => document.documentElement.scrollWidth), width);

    await change(true);
    await page.goto(teamPath);
    await page.getByRole('button', { name: 'Access groups', exact: true }).click();
    await page.getByRole('button', { name: 'New access group' }).click();
    await page.getByRole('textbox', { name: 'Access group name' }).fill(`Browser-team-${width}`);
    await page.getByRole('button', { name: 'Create access group' }).click();
    await expect(page.getByText(`Created Browser-team-${width}.`)).toBeVisible();
    await page.goto(repositoryPath);
    await page.getByRole('textbox', { name: 'Repository name', exact: false }).fill(`browser-repo-${width}`);
    await page.getByRole('button', { name: 'Create repository', exact: true }).click();
    await expect(page).toHaveURL(new RegExp(`/creation-member/browser-repo-${width}$`));
    assert.equal(await page.evaluate(() => document.documentElement.scrollWidth), width);
    await admin.close();
    await member.close();
    console.log(`Live instance creation controls and real create actions verified in Chromium at ${width}px ${colorScheme}.`);
  }
} finally {
  await browser.close();
}
