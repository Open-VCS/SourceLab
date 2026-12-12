#!/usr/bin/env node

/**
 * Deploy VersionLab to a remote server via SSH and Docker Compose.
 *
 * Required .env variables:
 *   VERSIONLAB_DEPLOY_HOST   — SSH target (e.g. user@hostname)
 *   VERSIONLAB_DEPLOY_PATH   — path on the server (e.g. /opt/versionlab)
 *
 * Builds the frontend locally as a preflight check, syncs the Go sources and
 * the existing Dockerfile/Compose files, then builds and starts the image on
 * the remote host. The Dockerfile compiles both the Go backend and the static
 * frontend; only Go and frontend sources are transferred.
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
  const host = process.env.VERSIONLAB_DEPLOY_HOST;
  const remotePath = process.env.VERSIONLAB_DEPLOY_PATH;

  if (!host) {
    error('VERSIONLAB_DEPLOY_HOST not set in .env (e.g. user@hostname)');
    process.exit(1);
  }
  if (!remotePath) {
    error('VERSIONLAB_DEPLOY_PATH not set in .env (e.g. /opt/versionlab)');
    process.exit(1);
  }

  function ssh(command) {
    return run('ssh', [
      '-o', 'StrictHostKeyChecking=accept-new',
      host,
      command,
    ]);
  }

  // ---- Build frontend locally as a preflight check ----------------

  log('Building frontend...');
  await run('npm', ['--prefix', 'apps/web', 'run', 'build']);

  // ---- Rsync Docker build context to server -----------------------

  log('Creating remote directory if needed...');
  await ssh('mkdir -p ' + remotePath);

  log('Syncing source files to server...');
  await run('rsync', [
    '-avz', '--delete',
    '-e', 'ssh -o StrictHostKeyChecking=accept-new',
    '--exclude=node_modules/',
    '--exclude=.svelte-kit/',
    '--exclude=build/',
    '--exclude=test-results/',
    '--exclude=coverage/',
    'go.mod',
    'go.sum',
    'config',
    'Dockerfile',
    'docker-compose.yml',
    'docker-compose.build.yml',
    '.env.prod',
    'cmd',
    'internal',
    'apps',
    host + ':' + remotePath + '/'
  ]);

  // ---- Package and start -----------------------------------------

  log('Applying production configuration...');
  await ssh('cd ' + remotePath + ' && cp .env.prod .env');

  log('Building Docker image and starting container...');
  await ssh(
    'cd ' + remotePath +
    ' && docker compose -f docker-compose.yml -f docker-compose.build.yml up -d --build'
  );

  log('Deploy complete!');
}

deploy().catch((e) => {
  error(e.message);
  process.exit(1);
});
