import { expect, type Page, test } from './fixture';

const slug = 'release-engineering-cinematic-rendering-tools-and-world-editing';
const team = 'Release Engineering, Cinematic Rendering and World Editing Tools';
const longName = 'specialized-high-fidelity-terrain-material-renderer-for-artists';
const nextName = 'native-cook-tools';
const repo = (title: string, i: number) => ({
  id: `00000000-0000-4000-8000-${String(i).padStart(12, '0')}`,
  title, href: `/${slug}/${title}`,
  description: i === 1 ? `asset://Development/${'RenderMaterialCompatibility'.repeat(5)}` : 'Public development tools.',
});
const firstPage = Array.from({ length: 20 }, (_, i) => repo(i === 0 ? longName : `cinematic-tool-${i + 1}`, i + 1));

async function openPublicTeam(page: Page, pending: Promise<200 | 503>, first = firstPage, last = [repo(nextName, 21)]) {
  let moreRequests = 0;
  await page.route(`**/api/v1/team-profiles/${slug}?*`, async (route) => {
    const request = route.request();
    const params = new URL(request.url()).searchParams;
    expect(request.method()).toBe('GET');
    expect(params.get('view')).toBe('public');
    const offset = Number(params.get('offset'));
    expect([0, 20]).toContain(offset);
    if (offset === 20 && ++moreRequests === 1 && (await pending) === 503) {
      return route.fulfill({ status: 503, json: { error: 'Temporary error' } });
    }
    return route.fulfill({ json: {
      name: team, slug, view: 'public', published: true, repositories: offset === 0 ? first : last,
      next_offset: offset === 0 && first.length === 20 ? 20 : null,
    } });
  });
  await page.goto(`/${slug}?view=public`);
  await expect(page.getByRole('heading', { name: team })).toBeVisible();
  await expect(page.getByRole('navigation', { name: 'Team view' })).toHaveCount(0);
  await expect(page.getByRole('button', { name: 'Members', exact: true })).toHaveCount(0);
  await expect(page.getByRole('button', { name: 'Publish profile', exact: true })).toHaveCount(0);
  const results = page.getByRole('region', { name: 'Public repositories' });
  return { results, more: results.getByRole('button', { name: 'Load more repositories' }), moreRequests: () => moreRequests };
}

for (const [width, colorScheme] of [[320, 'dark'], [390, 'light'], [1440, 'light']] as const) {
  test(`public team pagination retains focus through pending, retry and last page at ${width}px`, async ({ page }, info) => {
    test.skip(info.project.name !== 'preview', 'Controls the timing of a public Team response in the compiled frontend.');
    await page.setViewportSize({ width, height: 750 });
    await page.emulateMedia({ colorScheme });
    const pending = Promise.withResolvers<200 | 503>();
    const { results, more, moreRequests } = await openPublicTeam(page, pending.promise);
    const longRepo = results.getByRole('link', { name: longName });
    await expect(longRepo).toHaveAttribute('href', `/${slug}/${longName}`);
    await expect(results.getByRole('listitem')).toHaveCount(20);

    await more.focus();
    try {
      await page.keyboard.press('Enter');
      await expect.poll(moreRequests).toBe(1);
      const loading = results.getByRole('button', { name: 'Loading repositories…' });
      await expect(loading).toBeFocused();
      await expect(loading).toHaveAttribute('aria-disabled', 'true');
      await expect(longRepo).toBeVisible();
      await page.keyboard.press('Enter');
      await page.keyboard.press('Space');
      expect(moreRequests()).toBe(1);
    } finally {
      pending.resolve(503);
    }
    await expect(results.getByRole('alert')).toHaveText('Could not load more repositories.');
    const retry = results.getByRole('button', { name: 'Retry loading repositories' });
    await expect(retry).toBeFocused();
    await expect(retry).toBeEnabled();
    await expect(results.getByRole('listitem')).toHaveCount(20);
    await page.keyboard.press('Enter');

    const appended = results.getByRole('link', { name: nextName, exact: true });
    await expect(appended).toBeVisible();
    await expect(appended).toBeFocused();
    await expect(results.getByRole('listitem')).toHaveCount(21);
    await expect(results.getByRole('button')).toHaveCount(0);
    expect(moreRequests()).toBe(2);
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
  });
}

test('public team pagination does not reclaim focus after the reader tabs away', async ({ page }, info) => {
  test.skip(info.project.name !== 'preview', 'Controls the timing of a public Team response in the compiled frontend.');
  const pending = Promise.withResolvers<200 | 503>();
  const { results, more, moreRequests } = await openPublicTeam(page, pending.promise);
  const oldLast = results.getByRole('link', { name: 'cinematic-tool-20', exact: true });
  try {
    await more.press('Enter');
    await expect.poll(moreRequests).toBe(1);
    await page.keyboard.press('Shift+Tab');
    await expect(oldLast).toBeFocused();
  } finally {
    pending.resolve(200);
  }
  await expect(results.getByRole('link', { name: nextName, exact: true })).toBeVisible();
  await expect(oldLast).toBeFocused();
  expect(moreRequests()).toBe(1);
});

test('public team pagination returns focus to the results heading if the final page is empty', async ({ page }, info) => {
  test.skip(info.project.name !== 'preview', 'Uses a controlled public Team response in the compiled frontend.');
  const { results, more, moreRequests } = await openPublicTeam(page, Promise.resolve(200), firstPage, []);
  await more.press('Enter');
  await expect(results.getByRole('heading', { name: 'Public repositories' })).toBeFocused();
  await expect(results.getByRole('listitem')).toHaveCount(20);
  await expect(results.getByRole('button')).toHaveCount(0);
  expect(moreRequests()).toBe(1);
});

test('an empty public team profile fits at 320px and offers no pagination', async ({ page }, info) => {
  test.skip(info.project.name !== 'preview', 'Uses a controlled public Team response in the compiled frontend.');
  await page.setViewportSize({ width: 320, height: 750 });
  const { results, moreRequests } = await openPublicTeam(page, Promise.resolve(200), []);
  await expect(results.getByText('This team hasn’t published any repositories yet.')).toBeVisible();
  await expect(results.getByRole('button')).toHaveCount(0);
  expect(moreRequests()).toBe(0);
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(320);
});
