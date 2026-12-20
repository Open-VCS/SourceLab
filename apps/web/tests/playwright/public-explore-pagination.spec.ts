import { expect, type Page, test } from './fixture';

const longSlug = 'localization-cinematic-rendering-and-world-building-toolchain';
const repositories = Array.from({ length: 21 }, (_, i) => ({
  id: `00000000-0000-4000-8000-${String(i + 1).padStart(12, '0')}`,
  project_id: '00000000-0000-4000-8000-000000000042',
  owner: 'release-engineering', slug: i === 0 ? longSlug : `renderer-tools-${i + 1}`,
  description: '', visibility: 'public', archived: i === 20, issues_enabled: true, pulls_enabled: true,
  provisioning_state: 'active', lore_remote_name: `release-engineering/repo-${i + 1}`,
  lore_remote_url: null, created_at: '2026-12-01T00:00:00Z',
}));

async function openPublicExplore(page: Page, firstNext: Promise<200 | 503>) {
  let nextRequests = 0;
  const requests: { query: string; offset: number }[] = [];
  await page.route('**/api/v1/search/repositories?*', async (route) => {
    const request = route.request();
    const params = new URL(request.url()).searchParams;
    expect(request.method()).toBe('GET');
    expect(params.get('scope')).toBe('public');
    expect(params.get('limit')).toBe('21');
    const query = params.get('q') ?? '';
    const offset = Number(params.get('offset'));
    requests.push({ query, offset });
    if (offset === 20 && ++nextRequests === 1 && (await firstNext) === 503) {
      return route.fulfill({ status: 503, json: { error: 'Unavailable' } });
    }
    return route.fulfill({ json: repositories.filter((repo) => repo.slug.includes(query)).slice(offset, offset + 21) });
  });
  await page.goto('/');
  await page.goto('/explore');
  const first = page.getByRole('link', { name: new RegExp(longSlug) });
  await expect(first).toBeVisible();
  return {
    first, requests,
    next: page.getByRole('button', { name: 'Next', exact: true }),
    previous: page.getByRole('button', { name: 'Previous', exact: true }),
    last: page.getByRole('link', { name: /renderer-tools-21/ }),
    results: page.getByRole('region', { name: 'Repository results' }),
    search: page.getByRole('searchbox', { name: 'Search public repositories' }),
  };
}

for (const [width, colorScheme] of [[320, 'dark'], [390, 'light'], [1440, 'light']] as const) {
  test(`public Explore pagination keeps keyboard focus and avoids duplicate requests at ${width}px`, async ({ page }, info) => {
    test.skip(info.project.name !== 'preview', 'Controls pagination timing in the compiled frontend.');
    await page.setViewportSize({ width, height: 720 });
    await page.emulateMedia({ colorScheme });
    const pending = Promise.withResolvers<200 | 503>();
    const { first, next, previous, last, results, requests } = await openPublicExplore(page, pending.promise);
    const historyBefore = await page.evaluate(() => history.length);

    await next.focus();
    try {
      await page.keyboard.press('Enter');
      await expect.poll(() => requests.length).toBe(2);
      await expect(next).toBeFocused();
      await expect(next).toHaveAttribute('aria-disabled', 'true');
      await expect(first).toBeVisible();
      await page.keyboard.press('Enter');
      await page.keyboard.press('Space');
      expect(requests).toHaveLength(2);
    } finally {
      pending.resolve(503);
    }
    await expect(page.getByRole('alert')).toHaveText('Could not load this page. Try again.');
    await expect(next).toBeFocused();
    await expect(next).toBeEnabled();
    await expect(first).toBeVisible();

    await page.keyboard.press('Enter');
    await expect(last).toBeVisible();
    await expect(first).toBeHidden();
    await expect(results).toBeFocused();
    await page.keyboard.press('Tab');
    await expect(last).toBeFocused();
    await page.keyboard.press('Tab');
    await expect(previous).toBeFocused();
    await page.keyboard.press('Enter');
    await expect(first).toBeVisible();
    await expect(results).toBeFocused();
    expect(requests).toEqual([0, 20, 20, 0].map((offset) => ({ query: '', offset })));
    await expect(page).toHaveURL(/\/explore$/);
    expect(await page.evaluate(() => history.length)).toBe(historyBefore);
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
    await page.goBack();
    await expect(page).toHaveURL(/\/$/);
  });
}

test('public pagination does not take focus back from the search field', async ({ page }, info) => {
  test.skip(info.project.name !== 'preview', 'Controls pagination timing in the compiled frontend.');
  const pending = Promise.withResolvers<200 | 503>();
  const { next, last, search, requests } = await openPublicExplore(page, pending.promise);
  try {
    await next.press('Enter');
    await expect.poll(() => requests.length).toBe(2);
    await search.focus();
    await expect(search).toBeFocused();
  } finally {
    pending.resolve(200);
  }
  await expect(last).toBeVisible();
  await expect(search).toBeFocused();

  await search.fill('no-such-repository');
  await expect(page.getByRole('status')).toHaveText('No matching repositories.');
  await expect(search).toBeFocused();
  await expect(last).toBeHidden();
  expect(requests).toEqual([
    { query: '', offset: 0 },
    { query: '', offset: 20 },
    { query: 'no-such-repository', offset: 0 },
  ]);
});
