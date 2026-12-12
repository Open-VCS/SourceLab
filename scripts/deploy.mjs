#!/usr/bin/env node

/**
 * Deploy SourceLab to a remote server via SSH and Docker Compose.
 *
 * Run `just deploy` so the justfile loads `.env`, or export the variables
 * yourself. Direct invocations also load `.env` from the repository root when
 * Node supports process.loadEnvFile().
 *
 * Required .env variables:
 *   SOURCELAB_DEPLOY_HOST   — SSH target (e.g. user@hostname)
 *   SOURCELAB_DEPLOY_PATH   — absolute path on the server (e.g. /opt/sourcelab)
 *
 * Prerequisites:
 *   - Local: Node.js, npm with apps/web dependencies installed, rsync and ssh.
 *   - Local: a `.env.prod` file with the production Compose environment. The
 *     script copies it to `.env` on the server; `.dockerignore` keeps it out of
 *     the image build context.
 *   - Remote: Docker Engine with the Compose plugin, write access to
 *     SOURCELAB_DEPLOY_PATH, and network access to pull base images and fetch
 *     Go modules, npm packages, Rust crates, and the pinned Lore archives.
 *
 * Builds the frontend locally as a preflight check, syncs every input the
 * Dockerfile reads (Go sources, frontend sources, build scripts, Unreal
 * metadata sources, and .dockerignore), then builds and starts the image with
 * docker-compose.build.yml on the remote host.
 */

import { spawn } from 'node:child_process';
import { access } from 'node:fs/promises';
import { fileURLToPath, pathToFileURL } from 'node:url';
import { resolve } from 'node:path';

const repoRoot = fileURLToPath(new URL('..', import.meta.url));

// Keep these in sync with the Dockerfile and .dockerignore. deploy.test.mjs
// verifies that every local COPY input has a matching rsync source.
export const RSYNC_EXCLUDES = [
  'node_modules/',
  '.svelte-kit/',
  'build/',
  'test-results/',
  'coverage/',
  'tools/unreal-metadata/target/',
  'apps/web/static/unreal-metadata.wasm',
];

export const RSYNC_SOURCES = [
  '.dockerignore',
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
  'scripts',
  'tools',
];

export function shellQuote(value) {
  return "'" + String(value).replaceAll("'", "'\\''") + "'";
}

export function buildRsyncArgs(host, remotePath) {
  const target = remotePath.replace(/\/+$/, '') || '/';
  return [
    '-avz',
    '--delete',
    '-e',
    'ssh -o StrictHostKeyChecking=accept-new',
    ...RSYNC_EXCLUDES.map((pattern) => '--exclude=' + pattern),
    '--',
    ...RSYNC_SOURCES,
    host + ':' + shellQuote(target + '/'),
  ];
}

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

async function requirePath(path) {
  try {
    await access(path);
  } catch {
    throw new Error('required build input missing: ' + path);
  }
}

async function deploy() {
  const host = process.env.SOURCELAB_DEPLOY_HOST;
  const remotePath = process.env.SOURCELAB_DEPLOY_PATH;

  if (!host) {
    throw new Error(
      'SOURCELAB_DEPLOY_HOST is not set; add it to .env and run `just deploy`, ' +
      'or export it (e.g. user@hostname)'
    );
  }
  if (!remotePath) {
    throw new Error(
      'SOURCELAB_DEPLOY_PATH is not set; add it to .env and run `just deploy`, ' +
      'or export it (e.g. /opt/sourcelab)'
    );
  }
  if (!remotePath.startsWith('/')) {
    throw new Error(
      'SOURCELAB_DEPLOY_PATH must be an absolute path (e.g. /opt/sourcelab)'
    );
  }

  const target = remotePath.replace(/\/+$/, '') || '/';

  function ssh(command) {
    return run('ssh', [
      '-o', 'StrictHostKeyChecking=accept-new',
      '--',
      host,
      command,
    ]);
  }

  // Fail before touching the network or building anything if an input is
  // missing. .env.prod is local-only; it is copied to .env on the server.
  log('Checking deploy inputs...');
  try {
    await access('.env.prod');
  } catch {
    throw new Error(
      '.env.prod is missing; create it with the production Compose environment ' +
      '(see .env.example) before deploying'
    );
  }
  for (const source of RSYNC_SOURCES) {
    if (source !== '.env.prod') await requirePath(source);
  }

  // ---- Build frontend locally as a preflight check ----------------

  log('Building frontend...');
  await run('npm', ['--prefix', 'apps/web', 'run', 'build']);

  // ---- Rsync Docker build context to server -----------------------

  log('Creating remote directory if needed...');
  await ssh('mkdir -p -- ' + shellQuote(target));

  log('Syncing source files to server...');
  await run('rsync', buildRsyncArgs(host, target));

  // ---- Package and start -----------------------------------------

  log('Applying production configuration...');
  await ssh(
    'cd -- ' + shellQuote(target) +
    ' && cp -- .env.prod .env' +
    ' && chmod 600 -- .env'
  );

  log('Building Docker image and starting container...');
  await ssh(
    'cd -- ' + shellQuote(target) +
    ' && docker compose -f docker-compose.yml -f docker-compose.build.yml up -d --build'
  );

  log('Deploy complete!');
}

async function main() {
  process.chdir(repoRoot);
  if (typeof process.loadEnvFile === 'function') {
    try {
      process.loadEnvFile('.env');
    } catch (err) {
      if (err.code !== 'ENOENT') throw err;
    }
  }
  await deploy();
}

if (process.argv[1] && import.meta.url === pathToFileURL(resolve(process.argv[1])).href) {
  main().catch((e) => {
    error(e.message);
    process.exit(1);
  });
}
