import { spawn } from 'node:child_process';
import { createWriteStream, mkdirSync, rmSync } from 'node:fs';
import { setTimeout as sleep } from 'node:timers/promises';

const root = new URL('..', import.meta.url);
const logDir = new URL('../../.omo/evidence/task-3-forgejo-inspired-web-foundation/', root);
const dbPath = new URL('../../.data/actix-e2e.db', root);

export async function waitForActix(baseUrl, timeoutMs = 120_000) {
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
  throw new Error(`Actix did not become ready within ${timeoutMs}ms`);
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
  const log = createWriteStream(new URL('actix-e2e.log', logDir));
  const child = spawn('cargo', ['run', '-p', 'sourcelab-server', '--', 'serve'], { cwd: new URL('../../', root), env: { ...process.env, SOURCELAB_API_BIND: '127.0.0.1:18080' } });
  child.stdout.pipe(log);
  child.stderr.pipe(log);
  try {
    await waitForActix('http://127.0.0.1:18080');
    const vitest = spawn('npx', ['vitest', 'run', '--config', 'vitest.actix.config.ts'], { cwd: root, stdio: 'inherit' });
    if ((await new Promise((resolve) => vitest.on('exit', resolve))) !== 0) throw new Error('Actix Vitest contract failed');
    const playwright = spawn('npx', ['playwright', 'test', '--project=actix'], { cwd: root, stdio: 'inherit' });
    if ((await new Promise((resolve) => playwright.on('exit', resolve))) !== 0) throw new Error('Actix Playwright project failed');
  } finally {
    await stopProcess(child);
    log.end();
  }
}
