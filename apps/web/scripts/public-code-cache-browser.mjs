import { chromium, expect } from '@playwright/test';

const [origin, repository, repoId, branch, revision, feature, mode, pullId, sourceHead] = process.argv.slice(2);
const browser = await chromium.launch({
  headless: true,
  ...(process.env.SOURCELAB_TEST_CHROMIUM ? { executablePath: process.env.SOURCELAB_TEST_CHROMIUM } : {}),
});
const catalogPath = `/api/v1/repos/${repoId}/branch-catalog`;
const perBranchRequest = new RegExp(`^/api/v1/repos/${repoId}/branches/[^/]+/(tip|actions|updates|protection|archive|snapshot)$`);
const featureName = /(^|\/)fixture-source-only$/;
const branchesURL = new URL(`/${repository}/branches`, origin);
const defaultBranchName = /(^|\/)main$/;

async function checkPublicBranches(page, authenticated) {
  const traffic = [];
  const onRequest = request => traffic.push(new URL(request.url()));
  page.on('request', onRequest);
  const catalogResponse = page.waitForResponse(response => {
    const url = new URL(response.url());
    return url.pathname === catalogPath && url.searchParams.get('code_branch') === 'default' && response.status() === 200;
  }, { timeout: 20_000 });
  const [, response] = await Promise.all([page.goto(branchesURL.href), catalogResponse]);
  await expect(page.getByRole('heading', { name: 'Branches', exact: true })).toBeVisible();
  const main = page.getByRole('link', { name: defaultBranchName });
  const secondary = page.getByRole('link', { name: featureName });
  await expect(main).toBeVisible();
  await expect(secondary).toBeVisible();
  await expect(page.getByText('Default', { exact: true })).toBeVisible();
  const catalog = await response.json();
  expect(catalog.default_id).toBe(branch);
  expect(catalog.branches.find(item => item.id === branch)?.revision).toBe(revision);
  expect(catalog.branches.some(item => item.id === feature)).toBe(true);
  const featureURL = new URL(await secondary.getAttribute('href'), origin);
  expect(featureURL.searchParams.get('branch')).toBe(feature);
  expect(featureURL.searchParams.has('revision')).toBe(false);
  expect(traffic.filter(url => url.pathname === catalogPath).every(url => url.searchParams.get('code_branch') === 'default')).toBe(true);
  expect(traffic.filter(url => perBranchRequest.test(url.pathname))).toEqual([]);
  await expect(page.getByRole('button', { name: 'New branch', exact: true })).toHaveCount(0);
  const manage = page.getByRole('link', { name: 'Manage branches', exact: true });
  if (authenticated) {
    const privateCatalog = page.waitForResponse(response => {
      const url = new URL(response.url());
      return url.pathname === catalogPath && !url.searchParams.has('code_branch') && response.status() === 200;
    }, { timeout: 20_000 });
    await Promise.all([manage.click(), privateCatalog]);
    expect(new URL(page.url()).searchParams.get('scope')).toBe('accessible');
    await expect(page.getByRole('button', { name: 'New branch', exact: true })).toBeVisible();
    console.log('Signed-in owner reached the separate native branch management view and its New branch control.');
  } else {
    // The literal Branches route above and an attempted actor-specific
    // override must both keep the anonymous traffic on the shared catalog.
    const forced = new URL(branchesURL);
    forced.searchParams.set('scope', 'accessible');
    await page.goto(forced.href);
    await expect(secondary).toBeVisible();
    expect(traffic.filter(url => url.pathname === catalogPath).every(url => url.searchParams.get('code_branch') === 'default')).toBe(true);
    expect(traffic.filter(url => perBranchRequest.test(url.pathname))).toEqual([]);
    await expect(manage).toHaveCount(0);
    await expect(page.getByRole('link', { name: 'My accessible branches', exact: true })).toHaveCount(0);
    await secondary.click();
    await expect(page.getByRole('button', { name: 'source-only.txt', exact: true })).toBeVisible();
    expect(new URL(page.url()).searchParams.get('branch')).toBe(feature);
    console.log('Anonymous Branches used only the shared catalog and opened the real feature branch in Code.');
  }
}

async function checkCommit(page, onFeature = false) {
  const pin = onFeature ? sourceHead : revision;
  const title = onFeature ? 'Foreign public Code branch fixture' : 'Mirror git snapshot';
  const url = new URL(`/${repository}/commits`, origin);
  if (onFeature) url.searchParams.set('branch', feature);
  await page.goto(url.href);
  await page.getByRole('link', { name: pin.slice(0, 8), exact: true }).click();
  await expect(page.getByRole('heading', { name: new RegExp(title) })).toBeVisible();
  await expect(page.getByRole('region', {name: onFeature ? 'source-only.txt' : 'after-b.txt', exact: true}).locator('.diff-line--add code')).toHaveText(onFeature ? 'Should stay in the source repository' : 'Authoritative native revision B');
  await expect(page.getByRole('button', {name: 'Reload changes'})).toHaveCount(0);
  const parentRead = page.waitForResponse(r => new URL(r.url()).pathname.endsWith('/commit-details'));
  const [parentResponse] = await Promise.all([parentRead, page.getByRole('link', {name: /^Open parent commit/}).click()]);
  expect(parentResponse.status(), await parentResponse.text()).toBe(200);
  await expect(page.getByRole('heading', {name: 'Changes',exact:true})).toBeVisible();
  if (onFeature) {
    await expect(page.getByRole('region', {name:'after-b.txt',exact:true})).toBeVisible();
  } else {
    await expect(page.getByText('Initial commit.', {exact:false})).toBeVisible();
    await expect(page.getByRole('link', {name:'README.md', exact:true})).toBeVisible();
  }
}

async function checkGuestPull() {
  const page = await browser.newPage({ viewport: { width: 390, height: 850 } });
  const requests = [];
  page.on('request', (req) => requests.push(new URL(req.url()).pathname));
  const detail = `/api/v1/public/repositories/${repoId}/pulls/${pullId}`;
  await page.goto(new URL(`/${repository}?view=pulls`, origin).href);
  const pull = page.getByRole('link', { name: /Browse a public pull/ });
  await expect(pull).toHaveAttribute('href', `/${repository}/pulls/${pullId}`);
  await expect(page.getByRole('link', { name: 'New pull request' })).toHaveCount(0);
  await pull.click();
  await expect(page.locator('strong').filter({ hasText: /^published details$/ })).toBeVisible();
  await expect(page.locator('strong').filter({ hasText: /^published discussion$/ })).toBeVisible();
  await expect(page.getByRole('textbox', { name: /write a comment/i })).toHaveCount(0);
  const response = page.waitForResponse((r) => new URL(r.url()).pathname === `${detail}/compare`);
  await page.getByRole('button', { name: 'Changes', exact: true }).click();
  const compared = await response;
  expect(compared.status()).toBe(200);
  expect(await compared.json()).toMatchObject({ base: revision, head: sourceHead });
  await expect(page.getByRole('region', { name: 'source-only.txt', exact: true }).locator('.diff-line--add code'))
    .toHaveText('Should stay in the source repository');
  expect(requests.filter(path => path.startsWith('/api/v1/user/work/') || path === `/api/v1/repos/${repoId}/branches`)).toEqual([]);
  await page.close();
}

async function checkPrivateBranches() {
  const page = await browser.newPage({ viewport: { width: 390, height: 850 } });
  const requests = [];
  page.on('request', request => requests.push(new URL(request.url())));
  await page.goto(branchesURL.href);
  const rejection = page.getByRole('main').getByRole('alert');
  await expect(rejection).toBeVisible();
  await expect(rejection).toContainText('not found');
  await expect(page.getByRole('link', { name: defaultBranchName })).toHaveCount(0);
  await expect(page.getByRole('link', { name: featureName })).toHaveCount(0);
  expect(requests.filter(url => url.pathname === catalogPath || perBranchRequest.test(url.pathname))).toEqual([]);
  console.log('Anonymous Branches concealed the warmed repository after it became private.');
}

async function checkCodeAndBranches() {
  // Guest is deliberately the first actual Code viewer on this instance.
  for (const [width, authenticated] of [[1440, false], [390, true]]) {
    const page = await browser.newPage({ viewport: { width, height: 850 } });
    if (authenticated) {
      const result = await page.request.post(new URL('/api/v1/auth/login', origin).href, {
        headers: { Origin: origin },
        data: { email: 'mirrorowner@example.test', password: 'disposable-strong-password' },
      });
      expect(result.status()).toBe(200);
    }
    const url = new URL(`/${repository}`, origin);
    const tree = page.waitForResponse(response => {
      const request = new URL(response.url());
      return request.pathname === `/api/v1/repos/${repoId}/tree` &&
        ['default', branch].includes(request.searchParams.get('code_branch')) &&
        response.status() === 200;
    });
    await page.goto(url.href);
    // Cold native reads may span a legitimate retry when the short TTL expires.
    await expect(page.getByRole('button', { name: 'after-b.txt', exact: true })).toBeVisible({ timeout: 20_000 });
    const response = await tree;
    const root = await response.json();
    expect(root.verified_revision ?? root.revision).toBe(revision);
    expect(root.entries).toContainEqual({ path: 'after-b.txt', kind: 'file' });
    await expect(page.getByText('Initial version', { exact: true })).toBeVisible();
    await expect(page.getByRole('link', { name: revision.slice(0, 8), exact: true })).toBeVisible();
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(width);
    await page.getByRole('button', { name: 'after-b.txt', exact: true }).click();
    await expect(page.getByRole('heading', { name: 'after-b.txt', exact: true })).toBeVisible();
    await expect(page.getByText('Authoritative native revision B', { exact: true })).toBeVisible();
    console.log(`${authenticated ? 'Signed-in' : 'Anonymous first visitor'} received exact pushed tree, history, README and opened file at ${width}px.`);
    await checkPublicBranches(page, authenticated);
    await checkCommit(page, true);
    if (!authenticated) {
      await page.goto(new URL(`/${repository}/pulls/${pullId}`, origin).href);
      await page.getByRole('button', { name: 'Changes', exact: true }).click();
      await expect(page.locator('strong').filter({ hasText: /^published inline review$/ })).toBeVisible();
      await page.getByRole('button', { name: 'Show replies' }).click();
      await expect(page.locator('strong').filter({ hasText: /^published reply$/ })).toBeVisible();
      await expect(page.getByText('Never publish this pending comment.')).toHaveCount(0);
      await expect(page.getByRole('button', { name: /^(comment on|resolve thread|post reply)/i })).toHaveCount(0);
    }
    await page.close();
  }
}

try {
  if (mode === 'cold-commit') {
    const guest = await browser.newPage({ viewport: { width: 1440, height: 900 } });
    await checkCommit(guest);
    await guest.close();
  } else if (mode === 'private') await checkPrivateBranches();
  else if (mode === 'public-pull') await checkGuestPull();
  else await checkCodeAndBranches();
} finally {
  await browser.close();
}
