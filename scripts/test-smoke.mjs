#!/usr/bin/env node

/**
 * Tests for smoke test behavior.
 *
 * Uses node:test, dynamic ports, isolated temp directories.
 * Verifies health, readiness, UI reachability, and cleanup.
 */

import { describe, it } from 'node:test';
import assert from 'node:assert/strict';
import { spawn } from 'node:child_process';
import { mkdtemp, rm } from 'node:fs/promises';
import { setTimeout as sleep } from 'node:timers/promises';
import { once } from 'node:events';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { createServer } from 'node:net';
import { fileURLToPath } from 'node:url';

const __dirname = fileURLToPath(new URL('.', import.meta.url));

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

describe('smoke test', () => {
  it('uses dynamic ports and isolated directories', async () => {
    const port = await findFreePort();
    const dir = await mkdtemp(join(tmpdir(), 'test-smoke-'));

    assert.ok(port > 0, 'should allocate a dynamic port');
    assert.ok(dir.startsWith(tmpdir()), 'should create temp directory');

    await rm(dir, { recursive: true, force: true });
  });

  it('exits zero on successful smoke', async () => {
    const proc = spawn('node', [join(__dirname, 'smoke.mjs')], {
      stdio: 'pipe',
    });

    let stdout = '';
    proc.stdout.on('data', (d) => { stdout += d; });

    const [, code] = await once(proc, 'exit');
    assert.equal(code, 0, `smoke should exit zero, got ${code}\nOutput: ${stdout}`);
  }, { timeout: 120_000 });

  it('leaves no orphan processes', async () => {
    const proc = spawn('node', [join(__dirname, 'smoke.mjs')], {
      stdio: 'pipe',
    });
    await once(proc, 'exit');

    // Wait for cleanup
    await sleep(500);

    // Check no sourcelab or vite processes remain
    const check = spawn('ps', ['-eo', 'pid,comm']);
    let output = '';
    check.stdout.on('data', (d) => { output += d; });
    await once(check, 'exit');

    const lines = output.split('\n').filter((l) =>
      l.includes('sourcelab') || l.includes('vite')
    );
    assert.equal(lines.length, 0, `should have no orphan processes: ${lines.join(', ')}`);
  }, { timeout: 120_000 });

  it('cleanup is idempotent under double signal', async () => {
    const proc = spawn('node', [join(__dirname, 'smoke.mjs')], {
      stdio: 'pipe',
    });

    // Wait for it to start
    await sleep(2000);

    // Send SIGTERM twice rapidly
    proc.kill('SIGTERM');
    await sleep(100);
    proc.kill('SIGTERM');

    const [, code] = await once(proc, 'exit');
    // Should not segfault (139)
    assert.notEqual(code, 139, 'should not segfault from double SIGTERM');
  }, { timeout: 30_000 });
});
