#!/usr/bin/env node

/**
 * Run linting: go vet and Biome.
 */

import { spawn } from 'node:child_process';

function log(msg) {
  process.stdout.write(`[lint] ${msg}\n`);
}

function error(msg) {
  process.stderr.write(`[lint] ${msg}\n`);
}

function run(cmd, args) {
  return new Promise((resolve) => {
    const proc = spawn(cmd, args, { stdio: 'inherit' });
    proc.on('close', (code) => resolve(code ?? 1));
    proc.on('error', () => resolve(1));
  });
}

let exitCode = 0;

log('Running go vet...');
const goCode = await run('go', ['vet', './...']);
if (goCode !== 0) {
  error(`go vet failed (exit ${goCode})`);
  exitCode = 1;
}

log('Running biome check...');
const webCode = await run('npm', ['--prefix', 'apps/web', 'run', 'lint']);
if (webCode !== 0) {
  error(`biome check failed (exit ${webCode})`);
  exitCode = 1;
}

if (exitCode === 0) {
  log('All linting passed');
} else {
  error('Linting failed');
}

process.exit(exitCode);
