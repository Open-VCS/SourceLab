import { execFileSync } from 'node:child_process';
import { mkdir, mkdtemp, readFile, rm, writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { expect, test, type Request } from '@playwright/test';

const officialLore = process.env.VERSIONLAB_TEST_LORE;
const checkout = fileURLToPath(new URL('../../../..', import.meta.url));
const logoPath = 'apps/web/static/branding/versionlab.svg';
const architecturePath = 'Docs/assets/versionlab-architecture.svg';
const files = ['README.md', 'LICENSE', logoPath, architecturePath];

test('renders the unmodified VersionLab README through a native repository on desktop and mobile', async ({ browser, baseURL }, info) => {
  test.skip(info.project.name !== 'api' || !officialLore, 'Requires real VersionLab with Raster enabled and official Lore.');
  if (!baseURL || !officialLore) throw new Error('VersionLab and native Lore are required');
  const temporary = await mkdtemp(join(tmpdir(), 'source-readme-html-'));
  const setup = await browser.newContext({ baseURL });
  const outboundBadgeProxy = process.env.VERSIONLAB_TEST_README_BROWSER_PROXY;
  const badgeProxy = outboundBadgeProxy ? { server: outboundBadgeProxy, bypass: 'localhost,127.0.0.1' } : undefined;
  const username = `readme-${Date.now().toString(36)}`;
  try {
    const signedUp = await setup.request.post('/api/v1/auth/register', {
      headers: { Origin: baseURL },
      data: { username, email: `${username}@example.test`, password: 'disposable-readme-native-browser-passphrase' },
    });
    expect(signedUp.status()).toBe(201);
    const csrf = (await setup.cookies()).find(({ name }) => name === 'versionlab_csrf')?.value;
    if (!csrf) throw new Error('Expected CSRF cookie');
    const headers = { Origin: baseURL, 'X-CSRF-Token': csrf };
    const project = await setup.request.get('/api/v1/user/default-project');
    const { id: projectID } = await project.json() as { id: string };
    const created = await setup.request.post(`/api/v1/projects/${projectID}/repos`, {
      headers, data: { slug: 'documentation', visibility: 'private' },
    });
    expect(created.status()).toBe(201);
    const repo = await created.json() as { id: string; lore_remote_url: string };
    const credential = await setup.request.post('/api/v1/auth/lore-tokens', {
      headers, data: { name: 'Disposable README fixture', scopes: 'lore:read lore:write', expires_in_days: 30 },
    });
    expect(credential.status()).toBe(201);
    const { token } = await credential.json() as { token: string };
    const workspace = join(temporary, 'docs');
    const cli = (cwd: string, ...args: string[]) => execFileSync(officialLore, ['--non-interactive', ...args], {
      cwd, timeout: 30_000, env: { ...process.env, LORE_ACCESS_TOKEN: token,
        HOME: temporary, XDG_CONFIG_HOME: join(temporary, '.config'), XDG_DATA_HOME: join(temporary, '.share') },
      stdio: 'pipe',
    });
    cli(temporary, 'clone', repo.lore_remote_url, workspace);
    for (const path of files) {
      await mkdir(dirname(join(workspace, path)), { recursive: true });
      await writeFile(join(workspace, path), await readFile(join(checkout, path)));
    }
    const untrustedPath = 'untrusted.md';
    await writeFile(join(workspace, untrustedPath), [
      '<p align="center" onclick="document.body.dataset.executed=1">Allowed caption</p>',
      '<script>document.body.dataset.executed=2</script>',
      '<iframe src="https://untrusted.invalid/frame"></iframe>',
      '<img src="https://untrusted.invalid/image.svg" onerror="document.body.dataset.executed=3" alt="Blocked image">',
      '<a href="jav&#97;script:alert(1)">Unsafe link</a>',
      '<form action="https://untrusted.invalid/form"><input type="submit"></form>',
      '<svg xmlns="http://www.w3.org/2000/svg"><foreignObject><a href="https://untrusted.invalid/svg">bad</a></foreignObject></svg>',
    ].join('\n\n'));
    cli(workspace, 'stage', ...files, untrustedPath);
    cli(workspace, 'commit', 'Import exact VersionLab README and assets');
    cli(workspace, 'push');

    const readme = await setup.request.get(`/api/v1/repos/${repo.id}/readme`);
    const document = await readme.json() as { content: string; revision: string };
    expect(document.content).toBe(await readFile(join(checkout, 'README.md'), 'utf8'));
    expect(document.revision).toMatch(/^[a-f0-9]{64}$/);

    for (const [width, colorScheme] of [[1280, 'light'], [390, 'dark']] as const) {
      const context = await browser.newContext({ baseURL, storageState: await setup.storageState(), viewport: { width, height: 900 }, colorScheme, ...(badgeProxy ? { proxy: badgeProxy, ignoreHTTPSErrors: true } : {}) });
      try {
        const page = await context.newPage();
        const attemptedUntrusted: string[] = [];
        const badgeRequests: Request[] = [];
        page.on('request', (request) => {
          const url = new URL(request.url());
          if (url.hostname === 'untrusted.invalid' || (url.hostname === 'github.com' && url.pathname.endsWith('/badge.svg'))) {
            attemptedUntrusted.push(url.href);
          }
          if (url.hostname === 'img.shields.io') badgeRequests.push(request);
        });
        const route = `/${username}/documentation`;
        await page.goto(`${route}#features`);
        const region = page.getByRole('region', { name: 'README.md' });
        const title = region.getByRole('heading', { level: 1, name: 'VersionLab', exact: true });
        await expect(title).toBeVisible();
        expect(await title.evaluate((element) => getComputedStyle(element).textAlign)).toBe('center');
        const featureHeading = region.getByRole('heading', { level: 2, name: 'Features', exact: true });
        await expect(featureHeading).toBeInViewport();
        const logo = region.getByRole('img', { name: 'VersionLab logo', exact: true });
        await expect(logo).toHaveAttribute('width', '104');
        await logo.scrollIntoViewIfNeeded();
        await expect.poll(() => logo.evaluate((element: HTMLImageElement) => element.naturalWidth)).toBeGreaterThan(0);
        const local = new URL(await logo.getAttribute('src') ?? '', baseURL);
        expect(local.searchParams.get('path')).toBe(logoPath);
        expect(local.searchParams.get('revision')).toBe(document.revision);
        const architecture = region.getByRole('img', { name: /^VersionLab architecture/ });
        await architecture.scrollIntoViewIfNeeded();
        await expect.poll(() => architecture.evaluate((element: HTMLImageElement) => element.naturalWidth)).toBeGreaterThan(0);
        const goTo = region.getByRole('link', { name: 'Get started', exact: true });
        await goTo.click();
        const start = region.getByRole('heading', { level: 2, name: 'Get started', exact: true });
        await expect(start).toBeInViewport();
        expect(await page.evaluate(() => window.document.documentElement.scrollWidth)).toBe(width);

        const license = region.getByRole('link', { name: 'GPLv3 licence', exact: true });
        await expect(license).toHaveAttribute('href', new RegExp(`revision=${document.revision}`));
        expect(await region.getByRole('link', { name: 'Main branch CI', exact: true }).getAttribute('href')).toMatch(/^https:\/\/github\.com\/Open-VCS\/VersionLab\/actions/);
        for (const label of ['Main branch CI', 'GPLv3 licence', 'VersionLab container on GHCR']) {
          const badge = region.getByRole('img', { name: label, exact: true });
          await expect(badge).toHaveAttribute('crossorigin', 'anonymous');
          await expect(badge).toHaveAttribute('referrerpolicy', 'no-referrer');
          if (process.env.VERSIONLAB_TEST_LIVE_README_BADGES === '1') {
            await badge.scrollIntoViewIfNeeded();
            await expect.poll(() => badge.evaluate((element: HTMLImageElement) => element.naturalWidth), { timeout: 30_000 }).toBeGreaterThan(0);
          }
        }

        if (process.env.VERSIONLAB_TEST_LIVE_README_BADGES === '1') {
          expect(badgeRequests).toHaveLength(3);
          for (const request of badgeRequests) {
            const sent = await request.allHeaders();
            expect(sent.cookie).toBeUndefined();
            expect(sent.referer).toBeUndefined();
          }
        }
        const evidence = process.env.VERSIONLAB_TEST_README_SCREENSHOTS;
        if (evidence) {
          await mkdir(evidence, { recursive: true });
          await logo.scrollIntoViewIfNeeded();
          await page.screenshot({ path: join(evidence, `readme-${width}-${colorScheme}.png`) });
        }

        await page.goto(`${route}?file=${untrustedPath}&revision=${document.revision}`);
        const preview = page.locator('article.markdown-body').filter({ hasText: 'Allowed caption' });
        await expect(preview.getByText('Allowed caption')).toBeVisible();
        await expect(preview.locator('[onclick], [onerror], script, iframe, form, svg, [href^="javascript:"]')).toHaveCount(0);
        expect(await page.locator('body').getAttribute('data-executed')).toBeNull();
        expect(attemptedUntrusted).toEqual([]);
      } finally {
        await context.close();
      }
    }
  } finally {
    await setup.close();
    await rm(temporary, { recursive: true, force: true });
  }
});

test('production surface uses the Main CI badge in VersionLab repository READMEs', async ({ page }) => {
  const repoID = '10000000-0000-4000-8000-000000000001';
  const revision = 'a'.repeat(64);
  const badge = 'https://github.com/Open-VCS/VersionLab/actions/workflows/ci.yml/badge.svg';
  await page.setViewportSize({ width: 390, height: 844 });
  await page.emulateMedia({ colorScheme: 'dark' });
  await page.route('**/api/v1/auth/me', (route) => route.fulfill({ status: 401, json: { error: 'not signed in' } }));
  await page.route('**/api/v1/repos/by-path/docs/source', (route) => route.fulfill({
    json: {
      id: repoID, project_id: repoID, owner: 'docs', slug: 'source', description: '',
      visibility: 'public', archived: false, issues_enabled: true, pulls_enabled: true,
      provisioning_state: 'active', lore_remote_name: 'docs/source', lore_remote_url: null,
      created_at: '2026-12-12T12:00:00Z',
    },
  }));
  await page.route('**/api/v1/preview-plugins', (route) => route.fulfill({
    json: { plugins: ['raster', 'media', 'glb', 'unreal'].map((id) => ({ id, name: id, description: id, enabled: id === 'raster' })) },
  }));
  await page.route(`**/api/v1/repos/${repoID}/tree`, (route) => route.fulfill({ json: { entries: [], revision } }));
  await page.route(`**/api/v1/repos/${repoID}/history?*`, (route) => route.fulfill({ json: { entries: [], total: 0, has_more: false } }));
  await page.route(`**/api/v1/repos/${repoID}/readme`, (route) => route.fulfill({
    json: { path: 'README.md', revision, content: [
      `<img src="${badge}?branch=main" alt="Main branch CI">`,
      `<img src="${badge}?branch=Dev" alt="Historical branch CI">`,
      `<img src="${badge}?branch=another" alt="Unsupported badge">`,
    ].join('\n\n') },
  }));
  await page.route('https://img.shields.io/**', (route) => route.fulfill({ status: 200, contentType: 'image/svg+xml', body: '<svg xmlns="http://www.w3.org/2000/svg" width="10" height="5"/>' }));
  await page.goto('/docs/source');
  for (const label of ['Main branch CI', 'Historical branch CI']) {
    const image = page.getByRole('img', { name: label, exact: true });
    await expect(image).toBeVisible();
    await expect(image).toHaveAttribute('src', 'https://img.shields.io/github/actions/workflow/status/Open-VCS/VersionLab/ci.yml?branch=main');
    await expect(image).toHaveAttribute('crossorigin', 'anonymous');
  }
  await expect(page.getByRole('img', { name: 'Unsupported badge' })).toHaveCount(0);
});
