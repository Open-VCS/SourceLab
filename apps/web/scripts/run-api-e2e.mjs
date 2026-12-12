import { spawn } from 'node:child_process';
import { createWriteStream, mkdirSync, rmSync } from 'node:fs';
import { setTimeout as sleep } from 'node:timers/promises';
import { join } from 'node:path';

const root = new URL('..', import.meta.url);
const logDir = new URL('../../.omo/evidence/task-f3-versionlab-dogfooding-mvp/', root);
const dbPath = new URL('../../.data/api-e2e.db', root);

export async function waitForAPI(baseUrl, timeoutMs = 120_000) {
  const deadline = Date.now() + timeoutMs;
  while (Date.now() < deadline) {
    try {
      const [health, ready] = await Promise.all([fetch(`${baseUrl}/health`), fetch(`${baseUrl}/ready`)]);
      if (health.headers.get('content-type')?.includes('application/json') && ready.headers.get('content-type')?.includes('application/json')) return;
    } catch {
      // The child is still booting; bounded retry is intentional.
    }
    await sleep(500);
  }
  throw new Error(`VersionLab API did not become ready within ${timeoutMs}ms`);
}

export async function stopProcess(child) {
  if (child.exitCode !== null) return;
  child.kill('SIGTERM');
  const deadline = Date.now() + 10_000;
  while (child.exitCode === null && Date.now() < deadline) await sleep(100);
  if (child.exitCode === null) child.kill('SIGKILL');
}

if (import.meta.url === `file://${process.argv[1]}`) {
  mkdirSync(logDir, { recursive: true });
  rmSync(dbPath, { force: true });
  // Use an isolated Lore data root to avoid port/state conflicts.
  const loreDataRoot = new URL('../../.data/api-e2e-lore', root).pathname;
  rmSync(loreDataRoot, { force: true, recursive: true });
  mkdirSync(loreDataRoot, { recursive: true });
  const log = createWriteStream(new URL('api-e2e.log', logDir));
  const binary = new URL('../../.data/bin/versionlab', root);
  const child = spawn(binary.pathname, ['serve'], {
    cwd: new URL('../../', root),
    env: {
      ...process.env,
      VERSIONLAB_CONFIG_FILE: join(loreDataRoot, 'versionlab.toml'),
      VERSIONLAB_API_BIND: '127.0.0.1:18080',
      VERSIONLAB_PUBLIC_URL: 'http://127.0.0.1:18080',
      VERSIONLAB_DATABASE_URL: `sqlite://${dbPath.pathname}?mode=rwc`,
      VERSIONLAB_REPOSITORY_ROOT: new URL('../../.data/api-e2e-repos', root).pathname,
      VERSIONLAB_LORE_DATA_ROOT: loreDataRoot,
      VERSIONLAB_LORE_PORT: '41337',
      VERSIONLAB_LORE_HEALTH_PORT: '41339',
      VERSIONLAB_STATIC_ASSETS_PATH: new URL('build', root).pathname
    },
  });
  child.stdout.pipe(log);
  child.stderr.pipe(log);
  try {
    await waitForAPI('http://127.0.0.1:18080');
    const vitest = spawn('npx', ['vitest', 'run', '--config', 'vitest.api.config.ts'], { cwd: root, stdio: 'inherit' });
    if ((await new Promise((resolve) => vitest.on('exit', resolve))) !== 0) throw new Error('VersionLab API contract suite failed');
    // Playwright tests must pass — exit non-zero on failure.
    const playwright = spawn('npx', ['playwright', 'test', '--project=api', '--reporter=list', 'tests/playwright/api-browse.spec.ts', 'tests/playwright/smoke.spec.ts'], { cwd: root, stdio: 'inherit' });
    if ((await new Promise((resolve) => playwright.on('exit', resolve))) !== 0) throw new Error('VersionLab Playwright project failed');
  } finally {
    await stopProcess(child);
    log.end();
  }
}
