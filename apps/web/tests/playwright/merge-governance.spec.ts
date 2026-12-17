import { expect, test, type BrowserContext } from './fixture';

for (const [name, width, colorScheme] of [
  ['desktop', 1440, 'light'],
  ['mobile', 390, 'dark'],
] as const) {
  test(`real server: inspect and reset inherited merge rules on ${name}`, async ({ browser, baseURL }, info) => {
    test.skip(info.project.name !== 'api', 'Requires SourceLab with compiled frontend and stock Lore.');
    if (!baseURL) throw new Error('SourceLab URL is required');
    const tag = `${Date.now().toString(36)}-${name}`;
    const ownerName = `gov-owner-${tag}`;
    const owner = await browser.newContext({ baseURL, viewport: { width, height: 900 }, colorScheme });
    const outsider = await browser.newContext({ baseURL });
    async function register(context: BrowserContext, username: string) {
      const result = await context.request.post('/api/v1/auth/register', {
        headers: { Origin: baseURL ?? '' },
        data: { username, email: `${username}@example.test`, password: 'disposable-governance-browser-password' },
      });
      expect(result.status()).toBe(201);
      const csrf = (await context.cookies()).find(({ name }) => name === 'sourcelab_csrf')?.value;
      if (!csrf || !baseURL) throw new Error('Sign-up did not return CSRF cookie');
      return { Origin: baseURL, 'X-CSRF-Token': csrf };
    }
    try {
      const headers = await register(owner, ownerName);
      const outsiderHeaders = await register(outsider, `gov-other-${tag}`);
      async function create(path: string, data: object) {
        const result = await owner.request.post(path, { headers, data });
        expect(result.status(), `${path}: ${await result.text()}`).toBe(201);
        return await result.json() as { id: string };
      }
      const org = await create('/api/v1/teams', { name: 'Governance Lab', slug: `lab-${tag}` });
      const orgPath = `/api/v1/teams/${org.id}`;
      const project = await create(`${orgPath}/projects`, { name: 'Build tooling', slug: 'build' });
      await create(`/api/v1/projects/${project.id}/repos`, { slug: 'build-tools', visibility: 'private' });
      const page = await owner.newPage();
      await page.goto(`/dashboard/directory?view=team&id=${org.id}`);
      await page.getByRole('button', { name: 'Merge policies' }).click();
      const commitCap = page.getByLabel('Maximum source-only commits per pull request');
      await commitCap.fill('50');
      await page.getByLabel('Team approval minimum').fill('2');
      await page.getByLabel('Team required external check contexts').fill('ci/team');
      await page.getByLabel('Require the exact reviewed source revision for this team').check();
      await page.getByLabel('Require resolved review discussions for this team').check();
      await page.getByLabel('Require fresh approvals after source refresh for this team').check();
      await page.getByLabel('Require Code Owner approvals for this team').check();
      await page.getByLabel('Keep source branches after pull request merges').check();
      await expect(page.getByText('Unsaved changes')).toBeVisible();
      await page.getByRole('button', { name: 'Save policy' }).click();
      await expect(page.getByText('Effective team minimum: 2.')).toBeVisible();
      await expect(page.getByText('Saved effective limit: 50.')).toBeVisible();
      await expect(page.getByText('Saved effective Team checks: ci/team.')).toBeVisible();
      await expect(page.getByText('Saved effective Team rule: required.')).toBeVisible();
      await expect(page.getByText('Saved effective rule: required.')).toBeVisible();
      await expect(page.getByText('Saved effective Code Owner rule: required.')).toBeVisible();
      await expect(page.getByText('Saved effective source branch rule: keep.')).toBeVisible();
      expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
      const denied = await outsider.request.put(`${orgPath}/merge-governance`, { headers: outsiderHeaders, data: { minimum_approvals: 0 } });
      expect(denied.status()).toBe(403);

      await page.goto(`/${ownerName}/build-tools/settings/pulls`);
      await expect(page.getByText('Effective minimum: 2.')).toBeVisible();
      await expect(page.getByText('Saved effective limit: 50.')).toBeVisible();
      await expect(page.getByText('Saved effective rule: required.')).toBeVisible();
      await expect(page.getByText('Saved effective discussion rule: required.')).toBeVisible();
      const freshApproval = page.getByLabel('Require fresh approvals when the source revision is refreshed');
      await expect(freshApproval).toBeChecked();
      await freshApproval.uncheck();
      const retain = page.getByLabel('Keep source branches after pull request merges');
      await expect(retain).not.toBeChecked();
      await expect(page.getByText('Saved effective source branch rule: keep.')).toBeVisible();
      await retain.check();
      const repoDiscussions = page.getByLabel('Require resolved review discussions for this repository');
      await expect(repoDiscussions).not.toBeChecked();
      await repoDiscussions.check();
      const codeOwner = page.getByLabel('Require Code Owner approval');
      await expect(codeOwner).not.toBeChecked();
      await expect(page.getByText('Saved effective Code Owner rule: required.')).toBeVisible();
      await codeOwner.check();
      const repoPin = page.getByLabel('Require the exact reviewed source revision for this repository');
      await expect(repoPin).not.toBeChecked();
      await repoPin.check();
      const repoChecks = page.getByLabel('Repository required external check contexts');
      await repoChecks.fill('ci/repo');
      await commitCap.fill('30');
      await page.getByLabel('Repository approval minimum').fill('3');
      await page.getByRole('button', { name: 'Save changes', exact: true }).click();
      await expect(page.getByText('Effective minimum: 3.')).toBeVisible();
      await expect(page.getByText('Saved effective fresh approval rule: required.')).toBeVisible();
      await expect(page.getByText('Saved effective limit: 30.')).toBeVisible();
      await page.reload();
      await expect(freshApproval).not.toBeChecked();
      await expect(page.getByText('Saved effective fresh approval rule: required.')).toBeVisible();
      await expect(codeOwner).toBeChecked();
      await codeOwner.uncheck();
      await expect(retain).toBeChecked();
      await retain.uncheck();
      const effectiveChecks = page.getByRole('region', { name: 'Effective external check policy' });
      await expect(effectiveChecks.getByText('Saved effective checks: ci/repo, ci/team.')).toBeVisible();
      await repoChecks.fill('');
      await commitCap.fill('0');
      await repoPin.uncheck();
      await repoDiscussions.uncheck();
      await page.getByRole('button', { name: 'Use inherited minimum' }).click();
      await page.getByRole('button', { name: 'Save changes', exact: true }).click();
      await expect(page.getByText('Effective minimum: 2.')).toBeVisible();
      await expect(page.getByText('Saved effective limit: 50.')).toBeVisible();
      await expect(page.getByText('Saved effective rule: required.')).toBeVisible();
      await expect(effectiveChecks.getByText('Saved effective checks: ci/team.')).toBeVisible();
      await expect(page.getByText('Saved effective discussion rule: required.')).toBeVisible();
      await expect(repoDiscussions).not.toBeChecked();
      await expect(retain).not.toBeChecked();
      await expect(page.getByText('Saved effective source branch rule: keep.')).toBeVisible();
      await expect(codeOwner).not.toBeChecked();
      await expect(page.getByText('Saved effective Code Owner rule: required.')).toBeVisible();
      expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
    } finally {
      await owner.close();
      await outsider.close();
    }
  });
}
