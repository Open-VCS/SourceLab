#!/usr/bin/env node

/**
 * Isolated smoke test.
 *
 * Uses dynamic ports, temporary SQLite, bounded polling.
 * Verifies /health, /ready, and UI reachability.
 * Exits truthfully, leaves no children or temp state.
 */

import { spawn } from 'node:child_process';
import { mkdtemp, rm } from 'node:fs/promises';
import { setTimeout as sleep } from 'node:timers/promises';
import { once } from 'node:events';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { createServer } from 'node:net';

let serverProc = null;
let webProc = null;
let tempDir = null;
let cleaning = false;

function log(msg) {
  process.stdout.write(`[smoke] ${msg}\n`);
}

function error(msg) {
  process.stderr.write(`[smoke] ${msg}\n`);
}

async function findFreePort() {
  return new Promise((resolve, reject) => {
    const srv = createServer();
    srv.listen(0, '127.0.0.1', () => {
      const { port } = srv.address();
      srv.close(() => resolve(port));
    });
    srv.on('error', reject);
  });
}

function killGroup(proc) {
  if (!proc || proc.killed) return;
  try {
    process.kill(-proc.pid, 'SIGTERM');
  } catch {
    // already dead
  }
}

async function cleanup() {
  if (cleaning) return;
  cleaning = true;
  log('Cleaning up...');

  killGroup(webProc);
  killGroup(serverProc);

  await sleep(300);
  killGroup(webProc);
  killGroup(serverProc);

  if (tempDir) {
    await rm(tempDir, { recursive: true, force: true }).catch(() => {});
  }
  log('Cleanup complete');
}

function spawnDetached(cmd, args, env) {
  const proc = spawn(cmd, args, {
    detached: true,
    stdio: ['ignore', 'pipe', 'pipe'],
    env: { ...process.env, ...env },
  });
  proc.stdout?.on('data', (d) => process.stdout.write(d));
  proc.stderr?.on('data', (d) => process.stderr.write(d));
  return proc;
}

async function waitForPort(port, timeoutMs) {
  const deadline = Date.now() + timeoutMs;
  while (Date.now() < deadline) {
    try {
      const res = await fetch(`http://127.0.0.1:${port}/health`, {
        signal: AbortSignal.timeout(1000),
      });
      if (res.ok) return true;
    } catch {
      // not ready
    }
    await sleep(200);
  }
  return false;
}

// Signal handlers
process.on('SIGINT', async () => {
  await cleanup();
  process.exit(130);
});
process.on('SIGTERM', async () => {
  await cleanup();
  process.exit(143);
});

let exitCode = 0;

try {
  // Allocate isolated temp directory and dynamic ports
  tempDir = await mkdtemp(join(tmpdir(), 'versionlab-smoke-'));
  const apiPort = await findFreePort();
  const webPort = await findFreePort();
  const dbPath = join(tempDir, 'versionlab.db');
  const binary = join(tempDir, 'versionlab');

  log(`Isolated environment: ${tempDir}`);
  log(`Dynamic ports: API=${apiPort}, WEB=${webPort}`);

  // Build the backend once so both migrate and serve use the same binary
  log('Building backend...');
  const build = spawnDetached('go', ['build', '-o', binary, './cmd/versionlab']);
  const [buildCode] = await once(build, 'exit');
  if (buildCode !== 0) {
    error('Backend build failed');
    await cleanup();
    process.exit(1);
  }

  // Run migrations
  log('Applying database migrations...');
  const migrate = spawnDetached(binary, ['migrate'], {
    VERSIONLAB_DATABASE_URL: `sqlite://${dbPath}?mode=rwc`,
  });
  const [migrateCode] = await once(migrate, 'exit');
  if (migrateCode !== 0) {
    error('Migrations failed');
    await cleanup();
    process.exit(1);
  }

  // Start backend
  log(`Starting server on port ${apiPort}...`);
  serverProc = spawnDetached(binary, ['serve'], {
    VERSIONLAB_API_BIND: `127.0.0.1:${apiPort}`,
    VERSIONLAB_DATABASE_URL: `sqlite://${dbPath}?mode=rwc`,
  });

  // Wait for server readiness with child failure detection
  log('Waiting for server...');
  const serverReady = await waitForPort(apiPort, 30_000);
  if (!serverReady || serverProc.killed) {
    error('Server failed to start');
    await cleanup();
    process.exit(1);
  }
  log('Server is ready');

  // Start frontend
  log(`Starting frontend on port ${webPort}...`);
  webProc = spawnDetached('npm', [
    '--prefix', 'apps/web', 'run', 'dev', '--', '--port', String(webPort), '--host', '127.0.0.1',
  ]);

  // Wait for frontend readiness
  const webReady = await waitForPort(webPort, 15_000);
  if (!webReady || webProc.killed) {
    error('Frontend failed to start');
    await cleanup();
    process.exit(1);
  }
  log('Frontend is ready');

  // Verify /health
  log('Checking /health endpoint...');
  try {
    const healthRes = await fetch(`http://127.0.0.1:${apiPort}/health`, {
      signal: AbortSignal.timeout(5000),
    });
    const healthBody = await healthRes.json();
    if (healthRes.ok && healthBody.status === 'healthy') {
      log('Health check passed');
    } else {
      error(`Health check failed: ${healthRes.status}`);
      exitCode = 1;
    }
  } catch (e) {
    error(`Health check failed: ${e.message}`);
    exitCode = 1;
  }

  // Verify /ready
  log('Checking /ready endpoint...');
  try {
    const readyRes = await fetch(`http://127.0.0.1:${apiPort}/ready`, {
      signal: AbortSignal.timeout(5000),
    });
    const readyBody = await readyRes.json();
    if (readyRes.ok && readyBody.status === 'healthy') {
      log('Readiness check passed');
    } else {
      error(`Readiness check failed: ${readyRes.status}`);
      exitCode = 1;
    }
  } catch (e) {
    error(`Readiness check failed: ${e.message}`);
    exitCode = 1;
  }

  // Verify UI reachability
  log('Checking UI reachability...');
  try {
    const uiRes = await fetch(`http://127.0.0.1:${webPort}/`, {
      signal: AbortSignal.timeout(5000),
    });
    if (uiRes.ok) {
      log('UI reachability check passed');
    } else {
      error(`UI reachability check failed: ${uiRes.status}`);
      exitCode = 1;
    }
  } catch (e) {
    error(`UI reachability check failed: ${e.message}`);
    exitCode = 1;
  }

  // Verify no child died during checks
  if (serverProc.killed) {
    error('Server died during smoke test');
    exitCode = 1;
  }
  if (webProc.killed) {
    error('Frontend died during smoke test');
    exitCode = 1;
  }

  if (exitCode === 0) {
    log('Smoke test passed');
  } else {
    error('Smoke test failed');
  }
} catch (e) {
  error(`Unexpected error: ${e.message}`);
  exitCode = 1;
} finally {
  await cleanup();
}

process.exit(exitCode);
