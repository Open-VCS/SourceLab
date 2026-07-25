#!/usr/bin/env node

/**
 * Deploy SourceLab to a remote server via SSH and Docker Compose.
 *
 * Required .env variables:
 *   SOURCELAB_DEPLOY_HOST   — SSH target (e.g. user@hostname)
 *   SOURCELAB_DEPLOY_PATH   — path on the server (e.g. /opt/sourcelab)
 *
 * Builds the backend natively on the ARM64 server (cargo is installed),
 * builds the frontend locally, then packages everything into a minimal
 * Docker image via docker compose.
 *
 * Steps:
 *   1. Build frontend locally
 *   2. Rsync source + frontend build to server
 *   3. SSH: cargo build --release (native ARM64)
 *   4. SSH: copy .env.prod -> .env
 *   5. SSH: docker compose up -d --build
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

  function ssh(command) {
    return run('ssh', [
      '-o', 'StrictHostKeyChecking=accept-new',
      host,
      command,
    ]);
  }

  // ---- Build frontend locally -----------------------------------

  log('Building frontend...');
  await run('npm', ['--prefix', 'apps/web', 'run', 'build']);

  // ---- Rsync source + frontend build to server ------------------

  log('Creating remote directory if needed...');
  await ssh('mkdir -p ' + remotePath);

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
    '--exclude', '*',
    '-e', 'ssh -o StrictHostKeyChecking=accept-new',
    './',
    host + ':' + remotePath + '/'
  ]);

  log('Syncing frontend build...');
  await run('rsync', [
    '-avz', '--delete',
    '-e', 'ssh -o StrictHostKeyChecking=accept-new',
    'apps/web/build/',
    host + ':' + remotePath + '/web/'
  ]);

  // ---- Build backend on the ARM64 server ------------------------

  log('Building backend on server (ARM64 native)...');
  await ssh('cd ' + remotePath + ' && . "$HOME/.cargo/env" && RUSTFLAGS="--cfg uuid_unstable --cfg tokio_unstable" cargo build --release -p sourcelab-server');

  // ---- Package and start ----------------------------------------

  log('Applying production configuration...');
  await ssh('cd ' + remotePath + ' && cp .env.prod .env');

  log('Building Docker image and starting container...');
  await ssh('cd ' + remotePath + ' && docker compose up -d --build');

  log('Deploy complete!');
}

deploy().catch((e) => {
  error(e.message);
  process.exit(1);
});
