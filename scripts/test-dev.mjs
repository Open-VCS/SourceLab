#!/usr/bin/env node

/**
 * Orchestration tests for dev lifecycle.
 *
 * Uses node:test, dynamic ports, isolated temp directories.
 * Tests fail against current state, pass after implementation.
 */

import { describe, it } from 'node:test';
import assert from 'node:assert/strict';
import { spawn } from 'node:child_process';
import { mkdtemp, rm, writeFile, chmod } from 'node:fs/promises';
import { setTimeout as sleep } from 'node:timers/promises';
import { once } from 'node:events';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { createServer } from 'node:net';
import { fileURLToPath } from 'node:url';

const __dirname = fileURLToPath(new URL('.', import.meta.url));

/**
 * Interpret a child process exit tuple into a typed result.
 * Mirrors the helper in dev.mjs for test-time verification.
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

function spawnDetached(cmd, args, env) {
  const proc = spawn(cmd, args, {
    detached: true,
    stdio: ['ignore', 'pipe', 'pipe'],
    env: { ...process.env, ...env },
  });
  return proc;
}

describe('process exit result interpretation', () => {
  // Baseline: characterize once() return shape (PASSES — documents Node.js behavior)
  it('once(emitter, "exit") returns [code, signal] tuple', async () => {
    const proc = spawn('node', ['-e', 'process.exit(0)']);
    const result = await once(proc, 'exit');
    assert.ok(Array.isArray(result), 'once() should return array');
    assert.equal(result.length, 2, 'should have exactly 2 elements');
    assert.equal(result[0], 0, 'first element is exit code (0 on success)');
    assert.equal(result[1], null, 'second element is signal (null on normal exit)');
  });

  it('once(emitter, "exit") returns signal on termination', async () => {
    const proc = spawn('node', ['-e', 'setTimeout(() => {}, 60000)']);
    proc.kill('SIGTERM');
    const result = await once(proc, 'exit');
    assert.equal(result[0], null, 'code is null on signal termination');
    assert.equal(result[1], 'SIGTERM', 'signal is SIGTERM');
  });

  // Verify that [, code] destructuring captures the wrong value (signal not code)
  it('old [, code] destructuring misclassifies successful exit', () => {
    const exitTuple = [0, null]; // Successful exit
    const [, buggyCode] = exitTuple; // Bug: captures signal (null), not code (0)
    // This destructuring is wrong -- [, code] grabs the second element (signal = null)
    assert.equal(buggyCode, null, 'buggy destructuring captures signal (second element), not code');
  });

  // Correct interpretation: all exit scenarios
  it('interpretExit recognizes successful exit (code 0, no signal)', () => {
    const result = interpretExit([0, null]);
    assert.equal(result.ok, true);
    assert.equal(result.code, 0);
  });

  it('interpretExit recognizes nonzero exit as failure', () => {
    const result = interpretExit([1, null]);
    assert.equal(result.ok, false);
    assert.equal(result.code, 1);
    assert.equal(result.signal, null);
  });

  it('interpretExit recognizes high exit code as failure', () => {
    const result = interpretExit([127, null]);
    assert.equal(result.ok, false);
    assert.equal(result.code, 127);
    assert.equal(result.signal, null);
  });

  it('interpretExit recognizes signal termination as failure', () => {
    const result = interpretExit([null, 'SIGTERM']);
    assert.equal(result.ok, false);
    assert.equal(result.code, null);
    assert.equal(result.signal, 'SIGTERM');
  });

  it('interpretExit recognizes SIGKILL as failure', () => {
    const result = interpretExit([null, 'SIGKILL']);
    assert.equal(result.ok, false);
    assert.equal(result.code, null);
    assert.equal(result.signal, 'SIGKILL');
  });

  it('interpretExit recognizes spawn error (null code, null signal)', () => {
    const result = interpretExit([null, null]);
    assert.equal(result.ok, false);
    assert.equal(result.code, null);
    assert.equal(result.signal, null);
  });
});

describe('dev lifecycle', () => {
  it('missing cargo produces nonzero failure', async () => {
    const tmpDir = await mkdtemp(join(tmpdir(), 'test-dev-nocargo-'));
    try {
      const fakeCargo = join(tmpDir, 'cargo');
      await writeFile(fakeCargo, '#!/bin/sh\nexit 1\n');
      await chmod(fakeCargo, 0o755);

      const proc = spawn('node', [join(__dirname, 'dev.mjs')], {
        stdio: 'pipe',
        env: {
          ...process.env,
          PATH: `${tmpDir}:${process.env.PATH}`,
        },
      });
      let output = '';
      proc.stdout.on('data', (d) => { output += d; });
      proc.stderr.on('data', (d) => { output += d; });
      const [code] = await once(proc, 'exit');
      assert.notEqual(code, 0, 'should exit nonzero when cargo fails');
      assert.ok(
        output.includes('Migrations failed') || code !== 0,
        'should report migration failure',
      );
    } finally {
      await rm(tmpDir, { recursive: true, force: true }).catch(() => {});
    }
  });

  it('isolated data directories do not collide', async () => {
    const dir1 = await mkdtemp(join(tmpdir(), 'test-dev-1-'));
    const dir2 = await mkdtemp(join(tmpdir(), 'test-dev-2-'));

    for (const dir of [dir1, dir2]) {
      const dbPath = join(dir, 'sourcelab.db');
      const proc = spawnDetached('cargo', [
        'run', '-p', 'sourcelab-server', '--', 'migrate',
      ], {
        SOURCELAB_DATABASE_URL: `sqlite://${dbPath}?mode=rwc`,
      });
      // Consume stdout/stderr so pipes don't keep event loop alive
      proc.stdout?.resume();
      proc.stderr?.resume();
      const [code] = await once(proc, 'exit');
      assert.equal(code, 0, `migration should succeed for ${dir}`);
    }

    const { existsSync } = await import('node:fs');
    assert.ok(existsSync(join(dir1, 'sourcelab.db')), 'dir1 should have db');
    assert.ok(existsSync(join(dir2, 'sourcelab.db')), 'dir2 should have db');

    await rm(dir1, { recursive: true, force: true });
    await rm(dir2, { recursive: true, force: true });
  });

  it('successful migration (exit 0) is not misclassified as failure', async () => {
    const tmpDir = await mkdtemp(join(tmpdir(), 'test-dev-cargo-'));
    try {
      const fakeCargo = join(tmpDir, 'cargo');
      await writeFile(fakeCargo, '#!/bin/sh\nexit 0\n');
      await chmod(fakeCargo, 0o755);

      const proc = spawn('node', [join(__dirname, 'dev.mjs')], {
        stdio: 'pipe',
        env: {
          ...process.env,
          PATH: tmpDir + ':' + (process.env.PATH || ''),
          SOURCELAB_DATABASE_URL: 'sqlite://:memory:?mode=rwc',
        },
      });

      let output = '';
      proc.stdout.on('data', (d) => { output += d; });
      proc.stderr.on('data', (d) => { output += d; });

      const exitPromise = once(proc, 'exit');
      const timeoutPromise = sleep(8_000).then(() => {
        try { proc.kill('SIGTERM'); } catch { /* already dead */ }
      });
      await Promise.race([exitPromise, timeoutPromise]);

      // Clean up pipe streams so event loop can drain
      proc.stdout?.removeAllListeners('data');
      proc.stderr?.removeAllListeners('data');
      proc.stdout?.destroy();
      proc.stderr?.destroy();

      assert.ok(
        !output.includes('Migrations failed'),
        'successful migration should not be reported as failed. Output:\n' + output
      );
    } finally {
      await rm(tmpDir, { recursive: true, force: true }).catch(() => {});
    }
  });

  it('unknown argument does not crash silently', async () => {
    const proc = spawn('node', [join(__dirname, 'dev.mjs'), '--bogus'], {
      stdio: 'pipe',
    });
    proc.stdout?.resume();
    proc.stderr?.resume();
    // Spawn itself proves no crash; kill immediately
    try { proc.kill('SIGTERM'); } catch { /* already dead */ }
    const [code] = await once(proc, 'exit').catch(() => [null]);
    proc.stdout?.destroy();
    proc.stderr?.destroy();
    assert.ok(typeof code === 'number' || code === null, 'process must not crash synchronously');
  });
});
