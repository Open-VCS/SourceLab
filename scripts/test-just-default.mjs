#!/usr/bin/env node

/**
 * Regression test: bare `just` must display recipe help, not start dev.
 *
 * Fails if:
 *   - bare `just` spawns migrations/dev/server
 *   - bare `just` exits non-zero
 *   - bare `just` output lacks recipe listing
 *
 * Run: node scripts/test-just-default.mjs
 */

import { spawn } from 'node:child_process';
import { once } from 'node:events';
import { fileURLToPath } from 'node:url';
import { dirname, join } from 'node:path';

const __dirname = dirname(fileURLToPath(import.meta.url));

const FORBIDDEN_PATTERNS = [
  'node scripts/dev.mjs',
  '[dev] Building backend',
  '[dev] Applying database migrations',
  '[dev] Migrations failed',
  '[dev] Starting VersionLab server',
  '[dev] Starting frontend development server',
];

async function main() {
  let failures = 0;

  // ---- TEST 1: bare `just` shows help (exit 0, recipe list) ----
  {
    const proc = spawn('just', [], {
      stdio: 'pipe',
      cwd: join(__dirname, '..'),
      env: { ...process.env },
    });

    let stdout = '';
    let stderr = '';
    proc.stdout.on('data', (d) => { stdout += d; });
    proc.stderr.on('data', (d) => { stderr += d; });

    const timeout = setTimeout(() => {
      proc.kill('SIGKILL');
    }, 8_000);

    const [code] = await once(proc, 'exit');
    clearTimeout(timeout);

    const combined = stdout + stderr;

    // Must exit 0
    if (code !== 0) {
      process.stderr.write(`FAIL: bare \`just\` exited ${code} (expected 0)\n`);
      process.stderr.write(`stdout: ${stdout.slice(0, 500)}\n`);
      process.stderr.write(`stderr: ${stderr.slice(0, 500)}\n`);
      failures++;
    }

    // Must contain recipe listing
    if (!stdout.includes('Available recipes:')) {
      process.stderr.write('FAIL: output missing "Available recipes:"\n');
      failures++;
    }

    // Must list dev recipe
    if (!stdout.includes('dev')) {
      process.stderr.write('FAIL: output missing dev recipe listing\n');
      failures++;
    }

    // Must NOT contain dev execution patterns
    for (const pat of FORBIDDEN_PATTERNS) {
      if (combined.includes(pat)) {
        process.stderr.write(`FAIL: output contains forbidden pattern "${pat}"\n`);
        failures++;
      }
    }
  }

  // ---- TEST 2: `just --dry-run dev` still resolves to node scripts/dev.mjs ----
  {
    const proc = spawn('just', ['--dry-run', 'dev'], {
      stdio: 'pipe',
      cwd: join(__dirname, '..'),
    });

    let stdout = '';
    let stderr = '';
    proc.stdout.on('data', (d) => { stdout += d; });
    proc.stderr.on('data', (d) => { stderr += d; });

    const [code] = await once(proc, 'exit');

    if (code !== 0) {
      process.stderr.write(`FAIL: \`just --dry-run dev\` exited ${code} (expected 0)\n`);
      failures++;
    }
const combined = stdout + stderr;

    if (!combined.includes('node scripts/dev.mjs')) {
      process.stderr.write(`FAIL: \`just --dry-run dev\` missing dev command (got stdout: ${stdout}, stderr: ${stderr})\n`);
      failures++;
    }
  }

  if (failures > 0) {
    process.stderr.write(`\n${failures} test(s) FAILED\n`);
    process.exit(1);
  }

  process.stdout.write('[test-just-default] All tests passed\n');
  process.exit(0);
}

main();
