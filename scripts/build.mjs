#!/usr/bin/env node

/**
 * Build the Go backend and the static frontend.
 */

import { spawn } from 'node:child_process';
import { mkdir } from 'node:fs/promises';

function log(msg) {
  process.stdout.write(`[build] ${msg}\n`);
}

function error(msg) {
  process.stderr.write(`[build] ${msg}\n`);
}

function run(cmd, args, env) {
  return new Promise((resolve, reject) => {
    const proc = spawn(cmd, args, {
      stdio: 'inherit',
      env: { ...process.env, ...env },
    });
    proc.on('close', (code) => {
      if (code === 0) resolve();
      else reject(new Error(`${cmd} exited with code ${code}`));
    });
    proc.on('error', reject);
  });
}

let exitCode = 0;

try {
  log('Building frontend...');
  await run('npm', ['--prefix', 'apps/web', 'run', 'build']);
  log('Frontend build succeeded');

  log('Building backend...');
  await mkdir('.data/bin', { recursive: true });
  await run('go', ['build', '-o', '.data/bin/versionlab', './cmd/versionlab']);
  await run('go', ['build', '-o', '.data/bin/versionlabctl', './cmd/versionlabctl']);
  log('Backend build succeeded');
} catch (e) {
  error(e.message);
  exitCode = 1;
}

process.exit(exitCode);
