#!/usr/bin/env node

/**
 * Deploy SourceLab to a remote server via SSH and Docker Compose.
 *
 * Required .env variables:
 *   SOURCELAB_DEPLOY_HOST   — SSH target (e.g. user@hostname)
 *   SOURCELAB_DEPLOY_PATH   — path on the server (e.g. /opt/sourcelab)
 *
 * Rsyncs only the source files the Docker build needs to the server,
 * then builds and runs natively on ARM64.
 *
 * Steps:
 *   1. Rsync source (Cargo.toml, crates/, apps/web/, Dockerfile, etc.)
 *   2. SSH: copy .env.prod -> .env
 *   3. SSH: docker compose up -d --build
 */

import { spawn } from 'node:child_process';

function log(msg) {
  process.stdout.write('[deploy] ' + msg + '\n');
}

function error(msg) {
  process.stderr.write('[deploy] ' + msg + '\n');
}

function run(cmd, args) {
  return new Promise((resolve, reject) => {
    const proc = spawn(cmd, args, { stdio: 'inherit' });
    proc.on('close', (code) => {
      if (code === 0) resolve();
      else reject(new Error(cmd + ' exited with code ' + code));
    });
    proc.on('error', (err) => {
      if (err.code === 'ENOENT') {
        reject(new Error(cmd + ' not found - is it installed?'));
      } else {
        reject(err);
      }
    });
  });
}

async function deploy() {
  const host = process.env.SOURCELAB_DEPLOY_HOST;
  const remotePath = process.env.SOURCELAB_DEPLOY_PATH;

  if (!host) {
    error('SOURCELAB_DEPLOY_HOST not set in .env (e.g. user@hostname)');
    process.exit(1);
  }
  if (!remotePath) {
    error('SOURCELAB_DEPLOY_PATH not set in .env (e.g. /opt/sourcelab)');
    process.exit(1);
  }

  // Ensure remote directory exists
  log('Creating remote directory if needed...');
  await run('ssh', [
    '-o', 'StrictHostKeyChecking=accept-new',
    host,
    'mkdir -p ' + remotePath,
  ]);

  // Rsync only what the Docker build needs
  log('Syncing source files to server...');
  await run('rsync', [
    '-avz', '--delete',
    '--include', 'Cargo.toml',
    '--include', 'Cargo.lock',
    '--include', 'Dockerfile',
    '--include', 'docker-compose.yml',
    '--include', '.env.prod',
    '--include', 'crates/',
    '--include', 'crates/**',
    '--include', 'ThirdParty/',
    '--include', 'ThirdParty/**',
    '--include', 'apps/',
    '--include', 'apps/web/',
    '--exclude', 'apps/web/build/',
    '--exclude', 'apps/web/node_modules/',
    '--exclude', 'apps/web/.svelte-kit/',
    '--include', 'apps/web/**',
    '--exclude', '*',
    '-e', 'ssh -o StrictHostKeyChecking=accept-new',
    './',
    host + ':' + remotePath + '/'
  ]);

  // Apply production env on the server
  log('Applying production configuration...');
  await run('ssh', [
    '-o', 'StrictHostKeyChecking=accept-new',
    host,
    'cd ' + remotePath + ' && cp .env.prod .env',
  ]);

  // Build and start (ARM64 native on the server)
  log('Building Docker image and starting container...');
  await run('ssh', [
    '-o', 'StrictHostKeyChecking=accept-new',
    host,
    'cd ' + remotePath + ' && docker compose up -d --build',
  ]);

  log('Deploy complete!');
}

deploy().catch((e) => {
  error(e.message);
  process.exit(1);
});
