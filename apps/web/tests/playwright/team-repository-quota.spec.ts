import { expect, test } from './fixture';

for (const [name, width] of [['desktop', 1440], ['mobile', 390]] as const) {
  test(`Team repository quota blocks and then admits creation on ${name}`, async ({ page, context, baseURL }, info) => {
    test.skip(info.project.name !== 'api', 'Requires a real SourceLab instance with official Lore.');
    if (!baseURL) throw new Error('No SourceLab origin');
    await page.setViewportSize({ width, height: 900 });
    const actor = `quota-${name}-${Date.now().toString(36)}`;
    const registration = await context.request.post('/api/v1/auth/register', {
      headers: { Origin: baseURL },
      data: { username: actor, email: `${actor}@example.test`, password: 'disposable-quota-fixture-password' },
    });
    expect(registration.status(), await registration.text()).toBe(201);
    const token = (await context.cookies()).find(({ name }) => name === 'sourcelab_csrf')?.value;
    const headers = { Origin: baseURL, 'X-CSRF-Token': token ?? '' };
    const createdTeam = await context.request.post('/api/v1/teams', {
      headers, data: { slug: actor, name: 'Quota Team' },
    });
    expect(createdTeam.status(), await createdTeam.text()).toBe(201);
    const team: { id: string } = await createdTeam.json();
    const createdProject = await context.request.post(`/api/v1/teams/${team.id}/projects`, {
      headers, data: { slug: 'quota-project', name: 'Quota Project' },
    });
    expect(createdProject.status(), await createdProject.text()).toBe(201);
    const project: { id: string } = await createdProject.json();
    const create = (slug: string) => context.request.post(`/api/v1/projects/${project.id}/repos`, {
      headers, data: { slug, visibility: 'private' },
    });
    const first = await create('first');
    expect(first.status(), await first.text()).toBe(201);
    await page.goto(`/dashboard/directory?view=team&id=${team.id}`);
    await page.getByRole('button', { name: 'Repository creation', exact: true }).click();
    const quota = page.getByRole('region', { name: 'Managed repository quota' });
    const limit = quota.getByLabel('Team repository limit');
    await expect(limit).toHaveValue('0');
    await expect(quota.getByText('Slots used: 1.', { exact: false })).toBeVisible();
    await limit.fill('1');
    await quota.getByRole('button', { name: 'Save repository quota' }).click();
    await expect(quota.getByText('Effective Team limit: 1.')).toBeVisible();
    const rejected = await create('second');
    expect(rejected.status(), await rejected.text()).toBe(409);
    await quota.getByRole('button', { name: 'Use inherited limit' }).click();
    await quota.getByRole('button', { name: 'Save repository quota' }).click();
    await expect(quota.getByText('Effective Team limit: Unlimited.')).toBeVisible();
    const allowed = await create('second');
    expect(allowed.status(), await allowed.text()).toBe(201);
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
  });
}
