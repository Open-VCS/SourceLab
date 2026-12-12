#!/usr/bin/env node

/**
 * Development server lifecycle.
 *
 * Builds the Go backend, applies migrations, starts the server and the Vite
 * dev server. Forwards SIGINT/SIGTERM, fails when either child exits, and
 * cleans full process groups.
 */

import { spawn } from 'node:child_process';
import { mkdir } from 'node:fs/promises';
import { existsSync } from 'node:fs';
import { setTimeout as sleep } from 'node:timers/promises';
import { once } from 'node:events';
import { join } from 'node:path';

/**
 * Interpret a child process exit tuple into a typed result.
 *
 * @param {[number | null, string | null]} tuple - raw args from 'exit' event
 * @returns {{ ok: true, code: number } | { ok: false, code: number | null, signal: string | null }}
 */
function interpretExit([code, signal]) {
  if (code === 0 && signal == null) {
    return { ok: true, code: 0 };
  }
  return { ok: false, code, signal };
}

const API_PORT = process.env.VERSIONLAB_API_BIND?.split(':')[1] || '8080';
const WEB_PORT = '5173';
const DATA_DIR = process.env.VERSIONLAB_DATA_DIR || '.data';
const BINARY = join(DATA_DIR, 'bin', 'versionlab');
const defaultConfig = join(DATA_DIR, 'versionlab.toml');
const legacyConfig = join(DATA_DIR, 'sourcelab.toml');
const CONFIG_FILE = process.env.VERSIONLAB_CONFIG_FILE
  || process.env.VERSIONLAB_CONFIG
  || process.env.SOURCELAB_CONFIG_FILE
  || process.env.SOURCELAB_CONFIG
  || (!existsSync(defaultConfig) && existsSync(legacyConfig) ? legacyConfig : defaultConfig);
const TIMEOUT_MS = 30_000;

let serverProc = null;
let webProc = null;
let cleaning = false;

function log(msg) {
  process.stdout.write(`[dev] ${msg}\n`);
}

function error(msg) {
  process.stderr.write(`[dev] ${msg}\n`);
}

function killGroup(proc) {
  if (!proc || proc.killed) return;
  try {
    process.kill(-proc.pid, 'SIGTERM');
  } catch {
    // process already dead
  }
}

async function cleanup() {
  if (cleaning) return;
  cleaning = true;
  log('Shutting down...');

  killGroup(webProc);
  killGroup(serverProc);

  // The Go server keeps Lore alive while it drains and flushes (up to ~35s),
  // so give it time before forcing anything.
  if (serverProc && serverProc.exitCode === null) {
    await Promise.race([once(serverProc, 'exit'), sleep(40_000)]);
  }
  killGroup(webProc);
  killGroup(serverProc);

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

function spawnWait(cmd, args, env) {
  return new Promise((resolve, reject) => {
    const proc = spawn(cmd, args, {
      stdio: 'inherit',
      env: { ...process.env, ...env },
    });
    proc.on('exit', (code, signal) => {
      const result = interpretExit([code, signal]);
      if (result.ok) resolve();
      else reject(new Error(`${cmd} failed (exit=${code}, signal=${signal})`));
    });
    proc.on('error', reject);
  });
}

async function waitForPort(port, timeoutMs, healthPath = '/health') {
  const deadline = Date.now() + timeoutMs;
  while (Date.now() < deadline) {
    try {
      const res = await fetch(`http://127.0.0.1:${port}${healthPath}`,
        { signal: AbortSignal.timeout(1000) },
      );
      if (res.ok) return true;
    } catch {
      // not ready yet
    }
    await sleep(250);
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

// Build backend
try {
  await mkdir(join(DATA_DIR, 'bin'), { recursive: true });
  log('Building backend...');
  await spawnWait('go', ['build', '-o', BINARY, './cmd/versionlab']);
  log('Backend build succeeded');
} catch (e) {
  error(e.message);
  process.exit(1);
}

// Run migrations
log('Applying database migrations...');
const migrate = spawnDetached(BINARY, ['migrate'], { VERSIONLAB_CONFIG_FILE: CONFIG_FILE });
const migrateResult = interpretExit(await once(migrate, 'exit'));
if (!migrateResult.ok) {
  error(`Migrations failed (exit=${migrateResult.code}, signal=${migrateResult.signal})`);
  process.exit(1);
}

// Start backend
log(`Starting VersionLab server on port ${API_PORT}...`);
// A static-assets path from .env would serve a stale build instead of Vite.
delete process.env.VERSIONLAB_STATIC_ASSETS_PATH;
delete process.env.VERSIONLAB_WEB_DIR;
serverProc = spawnDetached(BINARY, ['serve'], {
  VERSIONLAB_CONFIG_FILE: CONFIG_FILE,
  VERSIONLAB_API_BIND: `127.0.0.1:${API_PORT}`,
  // The browser talks to Vite; Lore and native clients must reach the Go
  // listener directly, so the issuer and auth endpoint stay on the API port.
  VERSIONLAB_PUBLIC_URL: `http://127.0.0.1:${WEB_PORT}`,
  VERSIONLAB_LORE_AUTH_ISSUER: `http://127.0.0.1:${API_PORT}`,
  VERSIONLAB_LORE_AUTH_URL: `http://127.0.0.1:${API_PORT}`,
  VERSIONLAB_LORE_PUBLIC_URL: `lore://127.0.0.1:${process.env.VERSIONLAB_LORE_PORT || '41337'}`,
});

// Wait for server readiness
log('Waiting for server to be ready...');
if (!await waitForPort(API_PORT, TIMEOUT_MS)) {
  error('Server failed to start within timeout');
  await cleanup();
  process.exit(1);
}
log('Server is ready');

// Start frontend
log(`Starting frontend development server on port ${WEB_PORT}...`);
webProc = spawnDetached('npm', [
  '--prefix', 'apps/web', 'run', 'dev', '--', '--port', WEB_PORT, '--host', '127.0.0.1',
]);

// Wait for frontend readiness
log('Waiting for frontend to be ready...');
if (!await waitForPort(WEB_PORT, 15_000, '/')) {
  error('Frontend did not become ready within timeout');
  await cleanup();
  process.exit(1);
}
log('Frontend is ready');

// Monitor children
log('Development environment is running');
log(`  API:    http://127.0.0.1:${API_PORT}`);
log(`  Health: http://127.0.0.1:${API_PORT}/health`);
log(`  Ready:  http://127.0.0.1:${API_PORT}/ready`);
log(`  Web:    http://127.0.0.1:${WEB_PORT}          (Vite dev server)`);
log('');
log('Press Ctrl+C to stop');

// Wait for any child to exit
const exitPromise = new Promise((resolve) => {
  serverProc.on('exit', (code) => resolve({ who: 'server', code }));
  webProc.on('exit', (code) => resolve({ who: 'web', code }));
});

const { who, code } = await exitPromise;
if (cleaning) process.exit(0);
error(`${who} process exited with code ${code}`);
await cleanup();
process.exit(1);
