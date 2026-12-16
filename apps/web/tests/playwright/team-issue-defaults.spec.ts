import { expect, test } from './fixture';

for (const [view, width, colorScheme] of [['desktop', 1440, 'light'], ['mobile', 390, 'dark']] as const) {
  test(`team owner can set and reset repository defaults on ${view}`, async ({ browser, baseURL }, info) => {
    test.skip(info.project.name !== 'api', 'Requires a real SourceLab and native Lore server.');
    if (!baseURL) throw new Error('No SourceLab origin');
    const context = await browser.newContext({ baseURL, viewport: { width, height: 900 }, colorScheme });
    const outsider = await browser.newContext({ baseURL });
    try {
      const tag = Date.now().toString(36) + view;
      const actor = `issue-policy-${tag}`;
      for (const [session, username] of [[context, actor], [outsider, `issue-other-${tag}`]] as const) {
        const registration = await session.request.post('/api/v1/auth/register', {
          headers: { Origin: baseURL },
          data: { username, email: `${username}@example.test`, password: 'discardable-fixture-password' },
        });
        expect(registration.status()).toBe(201);
      }
      const token = (await context.cookies()).find(({ name }) => name === 'sourcelab_csrf')?.value;
      const headers = { Origin: baseURL, 'X-CSRF-Token': token ?? '' };
      const result = await context.request.post('/api/v1/teams', {
        headers, data: { slug: `issue-policy-${tag}`, name: 'Issue policy team' },
      });
      expect(result.status()).toBe(201);
      const team: { id: string } = await result.json();
      expect((await outsider.request.get(`/api/v1/teams/${team.id}/issue-defaults`)).status()).toBe(403);
      const page = await context.newPage();
      await page.goto(`/dashboard/directory?view=team&id=${team.id}`);
      await page.getByRole('button', { name: 'Repository creation', exact: true }).click();
      const chooser = page.getByLabel('Default issue setting');
      await expect(chooser).toHaveValue('inherit');
      await chooser.selectOption('disabled');
      await page.getByRole('button', { name: 'Save issue default' }).click();
      await expect(page.getByText('Effective team default: disabled.')).toBeVisible();
      await expect(page.getByRole('status').filter({ hasText: 'Team issue default saved.' })).toBeVisible();
      await page.reload();
      await page.getByRole('button', { name: 'Repository creation', exact: true }).click();
      await expect(chooser).toHaveValue('disabled');
      await chooser.selectOption('inherit');
      await page.getByRole('button', { name: 'Save issue default' }).click();
      await expect(page.getByText('Effective team default: enabled.')).toBeVisible();
      expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
      const policyPath = `/api/v1/teams/${team.id}/visibility-defaults`;
      expect((await outsider.request.get(policyPath)).status()).toBe(403);
      const outsiderToken = (await outsider.cookies()).find(({ name }) => name === 'sourcelab_csrf')?.value;
      expect((await outsider.request.put(policyPath, { headers: { Origin: baseURL, 'X-CSRF-Token': outsiderToken ?? '' }, data: { default: 'public' } })).status()).toBe(403);
      const projectRes = await context.request.post(`/api/v1/teams/${team.id}/projects`, {
        headers, data: { slug: 'visibility-project', name: 'Visibility Project' },
      });
      expect(projectRes.status()).toBe(201);
      const project: { id: string } = await projectRes.json();
      const visibility = page.getByLabel('Default repository visibility');
      await expect(visibility).toHaveValue('inherit');
      await visibility.selectOption('public');
      await page.getByRole('button', { name: 'Save visibility default' }).click();
      await expect(page.getByRole('status').filter({ hasText: 'Team visibility default saved.' })).toBeVisible();
      const destination = await context.request.get('/api/v1/user/repository-destinations');
      expect(destination.status()).toBe(200);
      expect(await destination.json()).toEqual(expect.arrayContaining([expect.objectContaining({ id: project.id, default_visibility: 'public' })]));
      const omitted = await context.request.post(`/api/v1/projects/${project.id}/repos`, {
        headers, data: { slug: 'inherit-public' },
      });
      expect(omitted.status(), await omitted.text()).toBe(201);
      const originalPublic: { id: string; visibility: string } = await omitted.json();
      expect(originalPublic.visibility).toBe('public');

      await page.goto(`/repositories/new?project=${project.id}`);
      const repositoryVisibility = page.getByLabel('Repository visibility', { exact: true });
      await expect(repositoryVisibility).toHaveValue('public');
      await repositoryVisibility.selectOption('private');
      await page.getByLabel('Repository name *').fill('explicit-private');
      const response = page.waitForResponse((r) => r.url().endsWith(`/api/v1/projects/${project.id}/repos`) && r.request().method() === 'POST');
      await page.getByRole('button', { name: 'Create repository', exact: true }).click();
      const created = await response;
      expect(created.status()).toBe(201);
      // Read the browser response once while its request still belongs to this page.
      const repo: { id: string; visibility: string } = await created.json();
      expect(repo).toEqual(expect.objectContaining({ visibility: 'private' }));
      await page.goto(`/dashboard/directory?view=team&id=${team.id}`);
      await page.getByRole('button', { name: 'Repository creation', exact: true }).click();
      await expect(visibility).toHaveValue('public');
      const requirePrivate = page.getByRole('checkbox', { name: 'Require private repositories' });
      await expect(requirePrivate).not.toBeChecked();
      await requirePrivate.check();
      await page.getByRole('button', { name: 'Save visibility default' }).click();
      await expect(page.getByText('Effective team default: private.')).toBeVisible();
      expect((await outsider.request.put(policyPath, { headers: { Origin: baseURL, 'X-CSRF-Token': outsiderToken ?? '' }, data: { require_private: false } })).status()).toBe(403);
      const publicDenied = await context.request.post(`/api/v1/projects/${project.id}/repos`, {
        headers, data: { slug: 'force-public', visibility: 'public' },
      });
      expect(publicDenied.status()).toBe(403);
      const republishDenied = await context.request.patch(`/api/v1/repos/${repo.id}`, { headers, data: { visibility: 'public' } });
      expect(republishDenied.status()).toBe(403);
      expect(await (await outsider.request.get(`/api/v1/repos/${originalPublic.id}`)).json()).toEqual(expect.objectContaining({ visibility: 'public' }));
      await page.goto(`/repositories/new?project=${project.id}`);
      await expect(repositoryVisibility).toHaveValue('private');
      await expect(repositoryVisibility).toHaveAccessibleDescription(/Team requires private repositories/);
      await expect(repositoryVisibility.getByRole('option', { name: 'Public', exact: true })).toHaveJSProperty('disabled', true);
      await page.goto(`/${actor}/explicit-private/settings/repository`);
      await expect(page.getByRole('combobox', { name: 'Visibility', exact: true })).toHaveAccessibleDescription(/Team requires private repositories/);
      await page.goto(`/dashboard/directory?view=team&id=${team.id}`);
      await page.getByRole('button', { name: 'Repository creation', exact: true }).click();
      await expect(requirePrivate).toBeChecked();
      await requirePrivate.uncheck();
      await page.getByRole('button', { name: 'Save visibility default' }).click();
      await expect(page.getByText('Effective team default: public.')).toBeVisible();
      await expect(visibility).toHaveValue('public');
      await visibility.selectOption('inherit');
      await page.getByRole('button', { name: 'Save visibility default' }).click();
      await expect(page.getByRole('status').filter({ hasText: 'Team visibility default saved.' })).toBeVisible();
      const reset = await context.request.get(policyPath);
      expect(await reset.json()).toEqual({ default: 'inherit', instance_visibility: 'private', effective_visibility: 'private' });
      const mirrorPolicy = `/api/v1/teams/${team.id}/mirroring-policy`;
      expect((await outsider.request.get(mirrorPolicy)).status()).toBe(403);
      await page.getByRole('button', { name: 'Mirroring policy', exact: true }).click();
      const mirrorChoice = page.getByLabel('Managed mirroring policy');
      const saveMirrorPolicy = page.getByRole('button', { name: 'Save managed mirroring policy' });
      await expect(mirrorChoice).toHaveValue('inherit');
      await mirrorChoice.selectOption('paused');
      await saveMirrorPolicy.click();
      await expect(page.getByText('Effective team policy: paused.')).toBeVisible();
      const mirrorPath = `/api/v1/repos/${repo.id}/mirrors`;
      const mirrorListing = await context.request.get(mirrorPath);
      expect(mirrorListing.status()).toBe(200);
      expect(await mirrorListing.json()).toEqual(expect.objectContaining({ team_paused: true, available: false }));
      expect((await context.request.post(mirrorPath, { headers, data: {} })).status()).toBe(403);
      await mirrorChoice.selectOption('inherit');
      await saveMirrorPolicy.click();
      await expect(page.getByText('Effective team policy: open.')).toBeVisible();
      expect(await (await context.request.get(mirrorPath)).json()).toEqual(expect.objectContaining({ team_paused: false }));
      await page.getByRole('button', { name: 'Issue board', exact: true }).click();
      const intake = page.getByLabel('New issue intake policy');
      await expect(intake).toHaveValue('inherit');
      await intake.selectOption('paused');
      await page.getByRole('button', { name: 'Save issue intake policy' }).click();
      await expect(page.getByText('Effective team policy: paused.')).toBeVisible();
      const issuePath = `/api/v1/repos/${repo.id}/issues`;
      expect((await context.request.post(issuePath, { headers, data: { title: 'Should wait', body: 'Team intake test' } })).status()).toBe(409);
      await intake.selectOption('inherit');
      await page.getByRole('button', { name: 'Save issue intake policy' }).click();
      await expect(page.getByText('Effective team policy: open.')).toBeVisible();
      expect((await context.request.post(issuePath, { headers, data: { title: 'Open again', body: 'Team intake test' } })).status()).toBe(201);
    } finally {
      await context.close();
      await outsider.close();
    }
  });
}
