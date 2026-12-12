import { expect, test, type BrowserContext } from '@playwright/test';

for (const viewport of [{ width: 390, height: 860, mode: 'dark' }, { width: 1440, height: 920, mode: 'light' }] as const) {
  test(`real server: govern team repository creation and deletion at ${viewport.width}px`, async ({ browser, baseURL }, info) => {
    test.skip(info.project.name !== 'api', 'Requires a disposable VersionLab server with built web assets and stock Lore.');
    if (!baseURL) throw new Error('VersionLab URL is required');
    test.setTimeout(30_000);
    const origin = baseURL;
    const tag = Date.now().toString(36) + viewport.width;
    const owner = await browser.newContext({ baseURL, viewport, colorScheme: viewport.mode });
    const developer = await browser.newContext({ baseURL, viewport, colorScheme: viewport.mode });
    async function register(context: BrowserContext, username: string) {
      const response = await context.request.post('/api/v1/auth/register', {
        headers: { Origin: origin },
        data: { username, email: `${username}@example.test`, password: 'disposable-governed-creation-passphrase' },
      });
      expect(response.status()).toBe(201);
      const csrf = (await context.cookies()).find(({ name }) => name === 'versionlab_csrf')?.value;
      if (!csrf) throw new Error('Expected authenticated session CSRF cookie');
      return { Origin: origin, 'X-CSRF-Token': csrf };
    }
    try {
      const ownerHeaders = await register(owner, `gov-owner-${tag}`);
      const developerName = `gov-dev-${tag}`;
      const developerHeaders = await register(developer, developerName);
      const orgResponse = await owner.request.post('/api/v1/teams', { headers: ownerHeaders, data: { name: 'Fixture Studio', slug: `gov-${tag}` } });
      expect(orgResponse.status()).toBe(201);
      const { id: org } = await orgResponse.json();
      const teamURL = `/api/v1/teams/${org}`;
      const projectResponse = await owner.request.post(`${teamURL}/projects`, { headers: ownerHeaders, data: { name: 'Animation show', slug: 'show' } });
      expect(projectResponse.status()).toBe(201);
      const { id: project } = await projectResponse.json();
      expect(project).toMatch(/^[a-f0-9-]{36}$/);
      const memberResponse = await owner.request.post(`${teamURL}/members`, { headers: ownerHeaders, data: { username: developerName, role: 'developer' } });
      expect(memberResponse.status()).toBe(201);
      const { id: developerMembership } = await memberResponse.json();
      const teamResponse = await owner.request.post(`${teamURL}/access-groups`, {
        headers: ownerHeaders, data: { name: 'Animation', membership_ids: [developerMembership], repositories: [] },
      });
      expect(teamResponse.status()).toBe(201);
      const { id: accessGroup, revision } = await teamResponse.json();
      const ownerPage = await owner.newPage();
      await ownerPage.goto(`/dashboard/directory?view=team&id=${org}`);
      await ownerPage.getByRole('button', { name: 'Repository creation', exact: true }).click();
      const projectChoice = ownerPage.getByRole('combobox', { name: 'Project', exact: true });
      await expect(projectChoice).toContainText('Animation show');
      await projectChoice.selectOption({ label: 'Animation show' });
      await expect(projectChoice).toHaveValue(project);
      const teamChoice = ownerPage.getByRole('combobox', { name: 'Governing access group', exact: true });
      await teamChoice.selectOption({ label: 'Animation' });
      await expect(teamChoice).toHaveValue(accessGroup);
      await ownerPage.getByLabel(developerName, { exact: true }).check();
      await ownerPage.getByRole('button', { name: 'Review policy change' }).click();
      await ownerPage.getByRole('button', { name: 'Confirm policy change' }).click();
      await expect(ownerPage.getByText('Repository creation policy saved.')).toBeVisible();
      expect(await ownerPage.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(viewport.width);

      const developerPage = await developer.newPage();
      await developerPage.goto(`/repositories/new?project=${project}`);
      await expect(developerPage.getByText('This is a repository governed by', { exact: false })).toContainText('Animation');
      await developerPage.getByRole('textbox', { name: /Repository name/ }).fill('feature-assets');
      const posted = developerPage.waitForResponse((response) => response.request().method() === 'POST' && response.url().endsWith(`/projects/${project}/repos`));
      await developerPage.getByRole('button', { name: 'Create repository', exact: true }).click();
      const created = await posted;
      expect(created.status()).toBe(201);
      const { id: repo } = await created.json();
      await expect(developerPage).toHaveURL(new RegExp(`/${developerName}/feature-assets`));

      await ownerPage.getByRole('button', { name: 'Access groups', exact: true }).click();
      await ownerPage.getByRole('button', { name: 'Animation', exact: true }).click();
      await ownerPage.getByRole('button', { name: 'Settings', exact: true }).click();
      await expect(ownerPage.getByText('1 governed repository prevents deletion.')).toBeVisible();
      await expect(ownerPage.getByRole('button', { name: 'Delete Animation', exact: true })).toBeDisabled();
      await expect(ownerPage.getByRole('button', { name: 'All access groups', exact: true })).toBeEnabled();

      const locked = await owner.request.delete(`${teamURL}/access-groups/${accessGroup}?revision=${revision}`, { headers: ownerHeaders });
      expect(locked.status()).toBe(409);
      expect((await locked.json()).error).toContain('delete the governed team repositories');
      const archived = await developer.request.patch(`/api/v1/repos/${repo}`, { headers: developerHeaders, data: { archived: true } });
      expect(archived.status()).toBe(200);
      expect((await owner.request.delete(`${teamURL}/access-groups/${accessGroup}?revision=${revision}`, { headers: ownerHeaders })).status()).toBe(409);
      const deletion = () => developer.request.delete(`/api/v1/repos/${repo}`, { headers: developerHeaders, data: { confirm: 'feature-assets' } });
      const archivedDeletion = await deletion();
      expect(archivedDeletion.status()).toBe(409);
      expect((await archivedDeletion.json()).error).toContain('unarchive');
      expect((await developer.request.patch(`/api/v1/repos/${repo}`, { headers: developerHeaders, data: { archived: false } })).status()).toBe(200);
      const deleted = await deletion();
      expect(deleted.status(), await deleted.text()).toBe(204);
      const policyPath = `${teamURL}/projects/${project}/repository-creation-policy`;
      const policy = await (await owner.request.get(policyPath)).json();
      expect((await owner.request.put(policyPath, { headers: ownerHeaders, data: { access_group_id: '', revision: policy.revision, allowed_membership_ids: [] } })).status()).toBe(204);
      expect((await owner.request.delete(`${teamURL}/access-groups/${accessGroup}?revision=${revision}`, { headers: ownerHeaders })).status()).toBe(204);
    } finally {
      await Promise.all([owner.close(), developer.close()]);
    }
  });
}
