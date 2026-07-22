#!/usr/bin/env node

/**
 * Build backend and frontend.
 */

import { spawn } from 'node:child_process';
import { once } from 'node:events';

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
  log('Building backend...');
  await run('cargo', ['build', '--workspace']);
  log('Backend build succeeded');

  log('Building frontend...');
  await run('npm', ['--prefix', 'apps/web', 'run', 'build']);
  log('Frontend build succeeded');
} catch (e) {
  error(e.message);
  exitCode = 1;
}

process.exit(exitCode);
