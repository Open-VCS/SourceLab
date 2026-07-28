#!/usr/bin/env node

/**
 * Run all tests: Rust, frontend, and orchestration.
 */

import { spawn } from 'node:child_process';
import { fileURLToPath } from 'node:url';
import { dirname, join } from 'node:path';

const __dirname = dirname(fileURLToPath(import.meta.url));

function log(msg) {
  process.stdout.write(`[test] ${msg}\n`);
}

function error(msg) {
  process.stderr.write(`[test] ${msg}\n`);
}

function run(cmd, args, opts = {}) {
  return new Promise((resolve) => {
    const proc = spawn(cmd, args, {
      stdio: 'inherit',
      env: { ...process.env, ...opts.env },
      cwd: opts.cwd,
    });
    proc.on('close', (code) => resolve(code ?? 1));
    proc.on('error', () => resolve(1));
  });
}

let exitCode = 0;

log('Running Rust tests...');
const rustCode = await run('cargo', ['test', '--workspace', '--tests', '--lib', '--exclude', 'sourcelab-lore-integration', '--exclude', 'lore-server']);
if (rustCode !== 0) {
  error(`Rust workspace tests failed (exit ${rustCode})`);
  exitCode = 1;
}
log('Running lore-integration lib tests...');
const liCode = await run('cargo', ['test', '-p', 'sourcelab-lore-integration', '--lib']);
if (liCode !== 0) {
  error(`Lore integration lib tests failed (exit ${liCode})`);
  exitCode = 1;
}

log('Running frontend tests...');
const webCode = await run('npm', ['run', 'test'], {
  cwd: join(__dirname, '..', 'apps', 'web'),
});
if (webCode !== 0) {
  error(`Frontend tests failed (exit ${webCode})`);
  exitCode = 1;
}

log('Running Playwright e2e tests (preview smoke)...');
const pwCode = await run('npx', ['playwright', 'test', '--project=preview', '--grep', 'landing|production surface'], {
  cwd: join(__dirname, '..', 'apps', 'web'),
});
if (pwCode !== 0) {
  error(`Playwright tests failed (exit ${pwCode})`);
  exitCode = 1;
}

log('Running orchestration tests...');
const orchCode = await run('node', [
  join(__dirname, 'test-dev.mjs'),
]);
if (orchCode !== 0) {
  error(`Orchestration tests failed (exit ${orchCode})`);
  exitCode = 1;
}

if (exitCode === 0) {
  log('All tests passed');
} else {
  error('Some tests failed');
}

process.exit(exitCode);
