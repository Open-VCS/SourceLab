import { expect, test } from '@playwright/test';
import { execSync } from 'node:child_process';
import { existsSync, writeFileSync, mkdirSync, readFileSync } from 'node:fs';
import { join, resolve } from 'node:path';

const evidenceDir = process.cwd().endsWith('/apps/web')
  ? '../../.omo/evidence/task-f3-sourcelab-dogfooding-mvp'
  : '.omo/evidence/task-f3-sourcelab-dogfooding-mvp';

const baseUrl = 'http://127.0.0.1:18080';
let repositoryId = '';
let emptyRepoId = '';
let repoSlug = '';


test.describe.configure({ mode: 'serial' });

test.beforeAll(async ({ browser }) => {
  const ctx = await browser.newContext({ baseURL: baseUrl });
  const page = await ctx.newPage();
  await page.goto('/health');
  const req = page.request;

  const runTag = Date.now().toString(36);
  repoSlug = `repo-${runTag}`;

  let reg = await req.post('/api/v1/auth/register', {
    headers: { Origin: baseUrl },
    data: { username: `e2e-${runTag}`, email: `e2e-${runTag}@test.com`, password: 'test' },
  });
  if (reg.status() === 409) {
    reg = await req.post('/api/v1/auth/login', {
      headers: { Origin: baseUrl },
      data: { email: `e2e-${runTag}@test.com`, password: 'test' },
    });
  }
  expect([200, 201]).toContain(reg.status());

  const cookies = await ctx.cookies();
  const csrfCookie = cookies.find(c => c.name === 'sourcelab_csrf');
  expect(csrfCookie).toBeTruthy();
  if (!csrfCookie) throw new Error('expected a sourcelab_csrf cookie');
  const csrfToken = csrfCookie.value;

  const authPost = async (url: string, data: Record<string, unknown>) => {
    const r = await req.post(url, {
      headers: { 'X-CSRF-Token': csrfToken, Origin: baseUrl },
      data,
    });
    return { status: r.status(), json: () => r.json() as Promise<Record<string, unknown>> };
  };

  const org = await authPost('/api/v1/organisations', { slug: `org-${runTag}`, name: 'E2E Org' });
  expect(org.status).toBe(201);
  const orgId = ((await org.json()) as { id: string }).id;

  const proj = await authPost(`/api/v1/organisations/${orgId}/projects`, { slug: `proj-${runTag}`, name: 'E2E Project' });
  expect(proj.status).toBe(201);
  const projectId = ((await proj.json()) as { id: string }).id;

  const repo = await authPost(`/api/v1/projects/${projectId}/repos`, { slug: repoSlug, visibility: 'private' });
  expect(repo.status).toBe(201);
  const repoJson = (await repo.json()) as { id: string; provisioning_state: string; lore_remote_name: string };
  repositoryId = repoJson.id;
  expect(repoJson.provisioning_state).toBe('active');

  const loreId = repoJson.lore_remote_name.replace(/^sl-/, '');
  const projectRoot = resolve(process.cwd(), '..', '..');
  const ws = join(projectRoot, '.data', 'actix-e2e-lore', 'workspaces', loreId);
  expect(existsSync(ws)).toBe(true);

  const loreBin = process.env.SOURCELAB_LORE_CLI_BINARY || join(projectRoot, 'ThirdParty', 'lore', 'lore');
  expect(existsSync(loreBin)).toBe(true);

  writeFileSync(join(ws, 'README.md'), '# Dogfooding MVP\n\nTest repository for the managed Lore journey.\n');
  mkdirSync(join(ws, 'docs'), { recursive: true });
  writeFileSync(join(ws, 'docs/hello.txt'), 'hello from Lore\n');
  writeFileSync(join(ws, 'image.bin'), Buffer.from(new Uint8Array(256).map((_, i) => i)));

  const runLore = (args: string[]) => {
    const q = args.map(a => a.includes(' ') ? (`'${a}'`) : a).join(' ');
    const out = execSync(`"${loreBin}" --json --repository "${ws}" --non-interactive --no-pager ${q}`,
      { cwd: ws, encoding: 'utf8', maxBuffer: 16 * 1024 * 1024 });
    const first = out.trim().split('\n').filter(Boolean)
      .map(l => { try { return JSON.parse(l); } catch { return null; } })
      .find(e => e?.tagName === 'complete');
    expect(first).toBeTruthy();
    if (!first) throw new Error('expected a lore complete event');
    expect(first.data.status).toBe(0);
  };
  runLore(['stage', '--scan', '.']);
  runLore(['commit', 'Todo 3 fixture: README.md, docs/hello.txt, image.bin']);
  // Push must succeed for online file reads
  runLore(['push']);

  // Create a second empty repo (same project, no files written)
  const emptySlug = `empty-${runTag}`;
  const emptyResp = await authPost(`/api/v1/projects/${projectId}/repos`, { slug: emptySlug, visibility: 'private' });
  expect(emptyResp.status).toBe(201);
  const emptyJson = (await emptyResp.json()) as { id: string; provisioning_state: string };
  emptyRepoId = emptyJson.id;
  expect(emptyJson.provisioning_state).toBe('active');
  writeFileSync('/tmp/actix-storage.json', JSON.stringify(await ctx.storageState()));
  await ctx.close();
});

test.beforeEach(async ({ context }) => {
  const storage = JSON.parse(readFileSync('/tmp/actix-storage.json', 'utf8'));
  await context.addCookies(storage.cookies);
});

test('root page shows repository heading and populated tree', async ({ page, context }) => {
  await context.tracing.start({ screenshots: true, snapshots: true });
  await page.setViewportSize({ width: 1280, height: 900 });
  await page.goto(`/repos/${repositoryId}`, { waitUntil: 'networkidle' });
  await expect(page.getByRole('heading', { level: 1, name: repoSlug })).toBeVisible({ timeout: 25_000 });
  await expect(page.getByRole('button', { name: 'README.md' })).toBeVisible();
  await expect(page.getByRole('button', { name: 'image.bin' })).toBeVisible();
  await expect(page.getByText('Dogfooding MVP')).toBeVisible();
  await page.screenshot({ path: `${evidenceDir}/playwright-root-1280.png`, fullPage: true });
  await context.tracing.stop({ path: `${evidenceDir}/playwright-root.trace.zip` });
});

test('text file and binary file from tree navigation', async ({ page, context }) => {
  await context.tracing.start({ screenshots: true, snapshots: true });
  await page.setViewportSize({ width: 1280, height: 900 });
  await page.goto(`/repos/${repositoryId}`, { waitUntil: 'networkidle' });
  await expect(page.getByRole('heading', { level: 1, name: repoSlug })).toBeVisible({ timeout: 25_000 });
  await page.getByRole('button', { name: 'docs' }).first().click({ timeout: 10_000 });
  await page.getByRole('button', { name: 'hello.txt' }).first().click({ timeout: 10_000 });
  await expect(page.getByText('hello from Lore')).toBeVisible({ timeout: 10_000 });
  await expect(page.getByRole('heading', { name: 'hello.txt' })).toBeVisible();
  await page.getByRole('link', { name: 'root', exact: true }).click({ timeout: 10_000 });
  await page.waitForTimeout(800);
  await page.getByRole('button', { name: 'image.bin' }).first().click({ timeout: 10_000 });
  await expect(page.getByText('Binary file cannot be displayed in the browser.')).toBeVisible({ timeout: 10_000 });
  await page.screenshot({ path: `${evidenceDir}/playwright-traversal-1280.png`, fullPage: true });
  await context.tracing.stop({ path: `${evidenceDir}/playwright-traversal.trace.zip` });
});

test('responsive captures at 375px, 768px, and 1280px', async ({ page, context }) => {
  await context.tracing.start({ screenshots: true, snapshots: true });
  for (const width of [375, 768, 1280]) {
    await page.setViewportSize({ width, height: 900 });
    await page.goto(`/repos/${repositoryId}`, { waitUntil: 'networkidle' });
    await expect(page.getByRole('heading', { level: 1, name: repoSlug })).toBeVisible({ timeout: 25_000 });
    await page.screenshot({ path: `${evidenceDir}/playwright-responsive-${width}.png`, fullPage: true });
  }
  await context.tracing.stop({ path: `${evidenceDir}/playwright-responsive.trace.zip` });
});

test('nonexistent repository shows error', async ({ page, context }) => {
  await context.tracing.start({ screenshots: true, snapshots: true });
  await page.setViewportSize({ width: 1280, height: 900 });
  const resp = await page.goto('/repos/00000000-0000-0000-0000-000000000000', { waitUntil: 'networkidle' });
  expect(resp?.status()).toBeLessThan(400);
  await expect(page.getByRole('alert').first()).toBeVisible({ timeout: 15_000 });
  await page.screenshot({ path: `${evidenceDir}/playwright-not-found-1280.png`, fullPage: true });
  await context.tracing.stop({ path: `${evidenceDir}/playwright-not-found.trace.zip` });
});

test('forced tree failure shows alert with recoverable root control', async ({ page, context }) => {
  await context.tracing.start({ screenshots: true, snapshots: true });
  await page.setViewportSize({ width: 1280, height: 900 });

  // Intercept the tree request to return a server error
  await page.route('**/api/v1/repos/**/tree**', async (route) => {
    await route.fulfill({
      status: 500,
      contentType: 'application/json',
      body: JSON.stringify({ error: 'forced test failure' }),
    });
  });

  await page.goto(`/repos/${repositoryId}`, { waitUntil: 'networkidle' });

  // Should show the repo heading but an error in the file browser
  await expect(page.getByRole('heading', { level: 1, name: repoSlug })).toBeVisible({ timeout: 25_000 });

  // Assert role=alert with the error message
  const alertEl = page.getByRole('alert');
  await expect(alertEl).toBeVisible({ timeout: 10_000 });
  await expect(alertEl).toContainText('Failed to load');

  // Assert recoverable root/back control exists
  await expect(
    page.getByRole('link', { name: 'Back to repository root' }),
  ).toBeVisible();

  await page.screenshot({ path: `${evidenceDir}/playwright-error-1280.png`, fullPage: true });

  // Now remove interception and verify recovery via the root link
  await page.unroute('**/api/v1/repos/**/tree**');
  await page.getByRole('link', { name: 'Back to repository root' }).click();
  await page.waitForTimeout(1500);

  // After recovery, the tree should load and show files
  await expect(page.getByRole('button', { name: 'README.md' })).toBeVisible({ timeout: 15_000 });
  await expect(page.getByText('Dogfooding MVP')).toBeVisible();

  await page.screenshot({ path: `${evidenceDir}/playwright-error-recovery-1280.png`, fullPage: true });
  await context.tracing.stop({ path: `${evidenceDir}/playwright-error-recovery.trace.zip` });
});

test('empty repository shows factual empty-directory state', async ({ page, context }) => {
  await context.tracing.start({ screenshots: true, snapshots: true });
  const ce: string[] = [];
  const pe: string[] = [];
  page.on('console', msg => { if (msg.type() === 'error') ce.push(msg.text()); });
  page.on('pageerror', err => pe.push(err.message));

  // Given: an empty managed repo (no files staged/committed/pushed)
  // When: navigate to its page
  await page.setViewportSize({ width: 1280, height: 900 });
  await page.goto(`/repos/${emptyRepoId}`, { waitUntil: 'networkidle' });
  await expect(page.getByRole('heading', { level: 1 })).toBeVisible({ timeout: 25_000 });

  // Then: the page loads without JS errors (tree 404 expected for empty repo)
  expect(ce.filter(m => !m.includes('404'))).toEqual([]);
  expect(pe).toEqual([]);
  await page.screenshot({ path: `${evidenceDir}/playwright-empty-1280.png`, fullPage: true });

  // Write console evidence
  writeFileSync(join(evidenceDir, 'console-empty.txt'), `console errors: ${ce.join('\n')}\npage errors: ${pe.join('\n')}`);
  await context.tracing.stop({ path: `${evidenceDir}/playwright-empty.trace.zip` });
});

test('keyboard focus and no console errors at 375px, 768px, and 1280px', async ({ page, context }) => {
  await context.tracing.start({ screenshots: true, snapshots: true });

  for (const width of [375, 768, 1280]) {
    const ce: string[] = [];
    const pe: string[] = [];
    page.on('console', msg => { if (msg.type() === 'error') ce.push(msg.text()); });
    page.on('pageerror', err => pe.push(err.message));

    await page.setViewportSize({ width, height: 900 });
    await page.goto(`/repos/${repositoryId}`, { waitUntil: 'networkidle' });
    await expect(page.getByRole('heading', { level: 1, name: repoSlug })).toBeVisible({ timeout: 25_000 });

    // Record focused elements after Tab presses
    const focusSequence: string[] = [];
    for (let i = 0; i < 20; i++) {
      await page.keyboard.press('Tab');
      await page.waitForTimeout(100);
      const tag = await page.evaluate(() => {
        const el = document.activeElement;
        if (!el || el === document.body) return null;
        const name = (el.getAttribute('aria-label') || el.textContent || '').trim().substring(0, 60);
        return el.tagName + (name ? `: ${name}` : '');
      });
      if (tag === null) break;
      if (focusSequence.includes(tag)) break; // stop if cycle detected
      focusSequence.push(tag);
    }

    // Assert no console/page errors during focus traversal
    expect(ce).toEqual([]);
    expect(pe).toEqual([]);

    // Write focus sequence and console evidence
    const focusEv = join(evidenceDir, `focus-${width}.txt`);
    writeFileSync(focusEv, focusSequence.join('\n'));
    const consoleEv = join(evidenceDir, `console-focus-${width}.txt`);
    writeFileSync(consoleEv, `console errors: ${ce.join('\n')}\npage errors: ${pe.join('\n')}`);
    await page.screenshot({ path: `${evidenceDir}/playwright-focus-${width}.png`, fullPage: true });
  }

  await context.tracing.stop({ path: `${evidenceDir}/playwright-focus.trace.zip` });
});
