import { expect, type Page, test } from './fixture';

const id = '00000000-0000-4000-8000-000000000051';
const slug = 'example-content';
const repoPath = `/river/${slug}`;
const pin = 'a'.repeat(64);
const originApi = `**/api/v1/repos/${id}`;
const repository = {
  id, archived: false, issues_enabled: true, pulls_enabled: true, owner: 'river', slug,
  project_id: '00000000-0000-4000-8000-000000000052', description: '',
  visibility: 'public', provisioning_state: 'active', lore_remote_name: slug,
  lore_remote_url: null, created_at: '2026-12-01T00:00:00Z',
};

async function publicReadOnly(page: Page) {
  await page.route(`**/api/v1/repos/by-path${repoPath}`, (route) => route.fulfill({ json: repository }));
  await page.route(`${originApi}/history**`, (route) => route.fulfill({ json: { entries: [], has_more: false } }));
}

for (const [width, colorScheme] of [[320, 'dark'], [390, 'light'], [1440, 'dark']] as const) {
  test(`private-or-missing repository stays generic at ${width}px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 820 });
    await page.emulateMedia({ colorScheme });
    await page.route('**/api/v1/repos/by-path/river/example-private-link', (route) =>
      route.fulfill({ status: 404, json: { error: 'Repository not found' } }));
    await page.goto('/river/example-private-link');
    await expect(page.getByRole('heading', { name: 'Repository not found' })).toBeVisible();
    await expect(page.getByRole('navigation', { name: 'Breadcrumb' })).toHaveCount(0);
    await expect(page.getByRole('button', { name: 'Code', exact: true })).toHaveCount(0);
    await expect(page.getByRole('link', { name: 'Back to dashboard' })).toBeVisible();
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
  });

  test(`public empty repository remains readable at ${width}px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 820 });
    await page.emulateMedia({ colorScheme });
    await publicReadOnly(page);
    await page.route(`${originApi}/tree**`, (route) => route.fulfill({ json: { entries: [], revision: pin } }));
    await page.goto(`${repoPath}?revision=${pin}`);
    await expect(page.getByRole('heading', { name: slug, level: 1 })).toBeVisible();
    await expect(page.getByText('This managed Lore directory contains no files.')).toBeVisible();
    await expect(page.getByRole('link', { name: 'Settings', exact: true })).toHaveCount(0);
    await expect(page.getByRole('button', { name: 'Retry', exact: true })).toHaveCount(0);
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
  });

  test(`recover failed pinned Code read in place with the keyboard at ${width}px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 820 });
    await page.emulateMedia({ colorScheme });
    await publicReadOnly(page);
    const root = `revision=${pin}&path=docs`;
    const file = `docs/hello.txt`;
    const label = 'docs';
    const name = 'hello.txt';
    let success = false;
    const requests: URLSearchParams[] = [];
    await page.route(`${originApi}/tree**`, (route) => route.fulfill({ json: { entries: [], revision: pin } }));
    await page.route(`${originApi}/file**`, (route) => {
      requests.push(new URL(route.request().url()).searchParams);
      return success
        ? route.fulfill({ json: { path: file, content: 'First line\nRecovered content\n', is_binary: false, revision: pin } })
        : route.fulfill({ status: 503, json: { error: 'Temporarily unable to load file.' } });
    });
    const filed = `${repoPath}?${root}&file=docs%2Fhello.txt&line=2#L2`;
    await page.goto(filed);
    const region = page.getByRole('region', { name: label, exact: true });
    const failure = region.getByRole('alert');
    await expect(failure).toContainText('Temporarily unable to load file.');
    await expect(failure.getByRole('link', { name: 'Back to repository root' })).toBeVisible();
    success = true;
    const retry = failure.getByRole('button', { name: 'Retry', exact: true });
    await expect(retry).toBeVisible({ timeout: 1500 });
    await retry.press('Enter');
    await expect(region.getByRole('heading', { name })).toBeVisible();
    await expect(region.getByText('Recovered content')).toBeVisible();
    await expect(region).toBeFocused();
    expect(new URL(page.url()).searchParams.get('file')).toBe(file);
    expect(new URL(page.url()).searchParams.get('revision')).toBe(pin);
    expect(new URL(page.url()).hash).toBe('#L2');
    expect(requests).toHaveLength(2);
    expect(requests.every(params => params.get('path') === file && params.get('revision') === pin)).toBe(true);
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
  });
}

test('directory Retry retains the pinned path and sends only one request when activated twice', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 820 });
  await publicReadOnly(page);
  let directoryRequests = 0;
  const release = Promise.withResolvers<void>();
  await page.route(`${originApi}/tree**`, async (route) => {
    const params = new URL(route.request().url()).searchParams;
    if (params.get('path') !== 'docs') return route.fulfill({ json: { entries: [], revision: pin } });
    expect(params.get('revision')).toBe(pin);
    if (++directoryRequests === 1) return route.fulfill({ status: 503, json: { error: 'Temporarily unable to load directory.' } });
    if (directoryRequests === 2) {
      await release.promise;
      return route.fulfill({ status: 503, json: { error: 'The directory is still unavailable.' } });
    }
    return route.fulfill({ json: { entries: [], revision: pin } });
  });

  await page.goto(`${repoPath}?path=docs&revision=${pin}`);
  const region = page.getByRole('region', { name: 'docs', exact: true });
  const retry = region.getByRole('button', { name: 'Retry', exact: true });
  await expect(region.getByRole('alert')).toContainText('Failed to load repository content');
  await retry.focus();
  try {
    await retry.evaluate((button: HTMLButtonElement) => { button.click(); button.click(); });
    await expect(region.getByRole('status')).toHaveText('Loading repository content…');
    await expect(region).toBeFocused();
    await expect.poll(() => directoryRequests).toBe(2);
  } finally {
    release.resolve();
  }
  await expect(region.getByRole('alert')).toContainText('Failed to load repository content');
  await expect(region).toBeFocused();
  await retry.press('Enter');
  await expect(region.getByText('This managed Lore directory contains no files.')).toBeVisible();
  await expect(region).toBeFocused();
  expect(directoryRequests).toBe(3);
  expect(new URL(page.url()).searchParams.get('path')).toBe('docs');
  expect(new URL(page.url()).searchParams.get('revision')).toBe(pin);
});

for (const status of [401, 403, 404]) {
  test(`Code does not offer Retry for a denied or concealed file (${status})`, async ({ page }) => {
    await publicReadOnly(page);
    await page.route(`${originApi}/tree**`, (route) => route.fulfill({ json: { entries: [], revision: pin } }));
    await page.route(`${originApi}/file**`, (route) => route.fulfill({
      status, json: { error: 'Temporarily unable to load file.' },
    }));
    await page.goto(`${repoPath}?revision=${pin}&file=docs%2Fexample.txt&line=1`);
    const error = page.getByRole('region', { name: 'Repository files' }).getByRole('alert');
    await expect(error).toContainText('This file is unavailable.');
    await expect(error.getByText('Temporarily unable to load file.')).toHaveCount(0);
    await expect(error.getByRole('button', { name: 'Retry', exact: true })).toHaveCount(0);
    await expect(error.getByRole('link', { name: 'Back to repository root' })).toBeVisible();
  });
}
