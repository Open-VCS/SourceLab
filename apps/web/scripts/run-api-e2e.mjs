import { spawn } from 'node:child_process';
import { createWriteStream, mkdirSync, rmSync } from 'node:fs';
import { join, resolve } from 'node:path';
import { setTimeout as sleep } from 'node:timers/promises';
import { isCliEntry } from './cli-entry.mjs';

const webRoot = resolve(import.meta.dirname, '..');
const repositoryRoot = resolve(import.meta.dirname, '../../..');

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
  throw new Error(`SourceLab API did not become ready within ${timeoutMs}ms`);
}

export async function stopProcess(child) {
  if (child.exitCode !== null) return;
  child.kill('SIGTERM');
  const deadline = Date.now() + 10_000;
  while (child.exitCode === null && Date.now() < deadline) await sleep(100);
  if (child.exitCode === null) child.kill('SIGKILL');
}

if (isCliEntry(import.meta.url, process.argv[1])) {
  const logDir = resolve(repositoryRoot, process.env.SOURCELAB_E2E_LOG_DIR ?? '.data/api-e2e-logs');
  const dbPath = resolve(repositoryRoot, '.data/api-e2e.db');
  mkdirSync(logDir, { recursive: true });
  rmSync(dbPath, { force: true });
  // Use an isolated Lore data root to avoid port/state conflicts.
  const loreDataRoot = resolve(repositoryRoot, '.data/api-e2e-lore');
  rmSync(loreDataRoot, { force: true, recursive: true });
  mkdirSync(loreDataRoot, { recursive: true });
  const log = createWriteStream(join(logDir, 'api-e2e.log'));
  const binary = resolve(repositoryRoot, '.data/bin/sourcelab');
  const child = spawn(binary, ['serve'], {
    cwd: repositoryRoot,
    env: {
      ...process.env,
      SOURCELAB_CONFIG_FILE: join(loreDataRoot, 'sourcelab.toml'),
      SOURCELAB_API_BIND: '127.0.0.1:18080',
      SOURCELAB_PUBLIC_URL: 'http://127.0.0.1:18080',
      SOURCELAB_DATABASE_URL: `sqlite://${dbPath}?mode=rwc`,
      SOURCELAB_REPOSITORY_ROOT: resolve(repositoryRoot, '.data/api-e2e-repos'),
      SOURCELAB_LORE_DATA_ROOT: loreDataRoot,
      SOURCELAB_LORE_PORT: '41337',
      SOURCELAB_LORE_HEALTH_PORT: '41339',
      SOURCELAB_STATIC_ASSETS_PATH: join(webRoot, 'build'),
    },
  });
  child.stdout.pipe(log);
  child.stderr.pipe(log);
  try {
    await waitForAPI('http://127.0.0.1:18080');
    const vitest = spawn('npx', ['vitest', 'run', '--config', 'vitest.api.config.ts'], { cwd: webRoot, stdio: 'inherit' });
    if ((await new Promise((done) => vitest.on('exit', done))) !== 0) throw new Error('SourceLab API contract suite failed');
    // Playwright tests must pass — exit non-zero on failure.
    const playwright = spawn('npx', ['playwright', 'test', '--project=api', '--reporter=list', 'tests/playwright/api-browse.spec.ts', 'tests/playwright/smoke.spec.ts', 'tests/playwright/repository-template.spec.ts', 'tests/playwright/team-milestones.spec.ts'], { cwd: webRoot, stdio: 'inherit' });
    if ((await new Promise((done) => playwright.on('exit', done))) !== 0) throw new Error('SourceLab Playwright project failed');
  } finally {
    await stopProcess(child);
    log.end();
  }
}
