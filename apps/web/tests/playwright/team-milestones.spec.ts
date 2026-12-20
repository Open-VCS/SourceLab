import { expect, test } from './fixture';

for (const width of [1440, 390]) {
  test(`plan a Team milestone across two real repositories at ${width}px`, async ({
    page,
    context,
    browser,
    baseURL,
  }, info) => {
    test.skip(
      info.project.name !== 'api',
      'Requires a real SourceLab and stock Lore.',
    );
    if (!baseURL) throw new Error('SourceLab origin required');
    const tag = 'tm-' + Date.now().toString(36) + '-' + width;
    const headers: Record<string, string> = { Origin: baseURL };
    const account = await context.request.post('/api/v1/auth/register', {
      headers,
      data: {
        username: tag,
        email: tag + '@example.test',
        password: 'disposable-developer-fixture-password',
      },
    });
    expect(account.status(), await account.text()).toBe(201);
    const csrf = (await context.cookies()).find(
      (c) => c.name === 'sourcelab_csrf',
    )?.value;
    if (!csrf) throw new Error('missing test session CSRF token');
    headers['X-CSRF-Token'] = csrf;
    async function create(
      path: string,
      data: Record<string, string>,
    ): Promise<{ id: string }> {
      const res = await context.request.post(path, { headers, data });
      expect(res.status(), await res.text()).toBe(201);
      return res.json();
    }
    const team = await create('/api/v1/teams', {
      slug: tag,
      name: 'Milestone Team',
    });
    const project = await create(`/api/v1/teams/${team.id}/projects`, {
      slug: 'game',
      name: 'Game',
    });
    const issues: string[] = [];
    for (const repo of ['engine', 'tools']) {
      const r = await create(`/api/v1/projects/${project.id}/repos`, {
        slug: repo,
        visibility: 'private',
      });
      const i = await create(`/api/v1/repos/${r.id}/issues`, {
        title: 'Ship ' + repo,
        body: 'Ready when tested.',
      });
      issues.push(i.id);
      if (repo === 'engine') {
        const closed = await context.request.post(
          `/api/v1/repos/${r.id}/issues/${i.id}/close`,
          { headers },
        );
        expect(closed.status(), await closed.text()).toBe(200);
      }
    }
    await page.setViewportSize({ width, height: 860 });
    await page.goto('/dashboard/directory?view=team&id=' + team.id);
    await page.getByRole('button', { name: 'Milestones', exact: true }).click();
    const view = page.getByRole('region', { name: 'Team milestones' });
    await view.getByLabel('New milestone title').fill('Release');
    await view.getByRole('button', { name: 'Create milestone' }).click();
    await view.getByRole('button', { name: 'Release', exact: true }).click();
    for (const [n, repo] of ['engine', 'tools'].entries()) {
      await view
        .getByRole('searchbox', { name: 'Find an issue to add' })
        .fill(repo);
      await view.getByRole('button', { name: 'Search issues' }).click();
      await view.getByRole('button', { name: 'Add Ship ' + repo }).click();
      await expect(
        view.getByRole('link', {
          name: new RegExp(repo + '#1: Ship ' + repo + '$'),
        }),
      ).toHaveAttribute('href', new RegExp('/issues/' + issues[n] + '$'));
    }
    await expect(
      view.getByText('open · 1 of 2 visible issues closed'),
    ).toBeVisible();
    await view.getByRole('button', { name: 'Close milestone' }).click();
    await expect(
      view.getByRole('button', { name: 'Reopen milestone' }),
    ).toBeVisible();
    await expect(
      view.getByRole('button', { name: 'Remove Ship engine' }),
    ).toHaveCount(0);
    await page.reload();
    await page.getByRole('button', { name: 'Milestones', exact: true }).click();
    await view.getByRole('button', { name: 'Release', exact: true }).click();
    await view.getByRole('button', { name: 'Reopen milestone' }).click();
    await view.getByRole('button', { name: 'Remove Ship tools' }).click();
    await expect(
      view.getByText('open · 1 of 1 visible issues closed'),
    ).toBeVisible();
    expect(
      await page.evaluate(() => document.documentElement.scrollWidth),
    ).toBe(width);
    const anon = await browser.newContext({ baseURL });
    try {
      expect(
        (
          await anon.request.get('/api/v1/teams/' + team.id + '/milestones')
        ).status(),
      ).toBe(401);
    } finally {
      await anon.close();
    }
  });
}
