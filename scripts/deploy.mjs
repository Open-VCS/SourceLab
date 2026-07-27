#!/usr/bin/env node

/**
 * Deploy SourceLab to a remote server via SSH and Docker Compose.
 *
 * Required .env variables:
 *   SOURCELAB_DEPLOY_HOST   — SSH target (e.g. user@hostname)
 *   SOURCELAB_DEPLOY_PATH   — path on the server (e.g. /opt/sourcelab)
 *
 * Optional .env variables:
 *   SOURCELAB_DEPLOY_PROFILE   — "release" (default) or "debug"
 *   SOURCELAB_DEPLOY_RUSTFLAGS — extra flags passed to RUSTFLAGS (e.g. "-C target-cpu=neoverse-n1")
 * Builds the backend inside a Docker rust container (consistent
 * toolchain, avoids host Rust version issues), builds the frontend
 * locally, then packages everything into a minimal Docker image.
 */

import { spawn } from 'node:child_process';

const PROFILE = process.env.SOURCELAB_DEPLOY_PROFILE || 'release';
const IS_RELEASE = PROFILE === 'release';

const CARGO_CACHE_VOL = 'sourcelab-cargo-cache';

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
    '-e', 'ssh -o StrictHostKeyChecking=accept-new',
    "--exclude=ThirdParty/lore-rust-library/target/",
    'Cargo.toml',
    'Cargo.lock',
    'Dockerfile',
    'docker-compose.yml',
    '.env.prod',
    'crates',
    'ThirdParty',
    host + ':' + remotePath + '/'
  ]);

  log('Syncing frontend build...');
  await run('rsync', [
    '-avz', '--delete',
    '-e', 'ssh -o StrictHostKeyChecking=accept-new',
    'apps/web/build/',
    host + ':' + remotePath + '/web/'
  ]);

  // ---- Build backend in Docker container ------------------------

  log('Setting up cargo cache volume...');
  await ssh('docker volume create ' + CARGO_CACHE_VOL + ' 2>/dev/null; true');

  const profileFlag = IS_RELEASE ? '--release' : '';
  const binaryDir = IS_RELEASE ? 'release' : 'debug';
  const extraRustFlags = process.env.SOURCELAB_DEPLOY_RUSTFLAGS || '';
  const rustFlags = ['--cfg uuid_unstable', '--cfg tokio_unstable', extraRustFlags].filter(Boolean).join(' ');
  const cflags = process.env.SOURCELAB_DEPLOY_CFLAGS || '';
  log('Building backend (' + PROFILE + ') in Docker container...');

  // Build env vars, omitting empty ones
  const envVars = [
    '-e RUSTFLAGS="' + rustFlags + '"',
    cflags ? '-e CFLAGS="' + cflags + '"' : '',
  ].filter(Boolean).join(' ');

  const buildCmd = [
    'docker run --rm',
    '-v ' + CARGO_CACHE_VOL + ':/usr/local/cargo/registry',
    '-v ' + remotePath + ':/app',
    '-w /app',
    envVars,
    'rust:slim-bookworm',
    'sh -c "apt-get update -qq && apt-get install -y -qq pkg-config libssl-dev ca-certificates g++ curl && rm -rf /var/lib/apt/lists/* && cargo build ' + profileFlag + ' -p sourcelab-server && cp target/' + binaryDir + '/sourcelab /app/sourcelab"',
  ].join(' ');

  await ssh(buildCmd);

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
