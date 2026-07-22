#!/usr/bin/env node

/**
 * Run type checks: cargo check and svelte-check.
 */

import { spawn } from 'node:child_process';

function log(msg) {
  process.stdout.write(`[check] ${msg}\n`);
}

function error(msg) {
  process.stderr.write(`[check] ${msg}\n`);
}

function run(cmd, args) {
  return new Promise((resolve) => {
    const proc = spawn(cmd, args, { stdio: 'inherit' });
    proc.on('close', (code) => resolve(code ?? 1));
    proc.on('error', () => resolve(1));
  });
}

let exitCode = 0;

log('Running cargo check...');
const rustCode = await run('cargo', ['check', '--workspace', '--all-targets']);
if (rustCode !== 0) {
  error(`cargo check failed (exit ${rustCode})`);
  exitCode = 1;
}

log('Running svelte-check...');
const webCode = await run('npm', ['--prefix', 'apps/web', 'run', 'check']);
if (webCode !== 0) {
  error(`svelte-check failed (exit ${webCode})`);
  exitCode = 1;
}

if (exitCode === 0) {
  log('All checks passed');
} else {
  error('Some checks failed');
}

process.exit(exitCode);
