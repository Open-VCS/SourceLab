import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import { test } from 'node:test';

import { RSYNC_SOURCES, buildRsyncArgs, shellQuote } from './deploy.mjs';

const repoRoot = new URL('..', import.meta.url);

function localCopySources(dockerfile) {
  const sources = [];
  for (const line of dockerfile.split('\n')) {
    const match = line.match(/^\s*COPY\s+(.+)$/);
    if (!match) continue;

    const tokens = match[1].trim().split(/\s+/);
    if (tokens.some((token) => token.startsWith('--from='))) continue;

    const args = tokens.filter((token) => !token.startsWith('--'));
    sources.push(...args.slice(0, -1));
  }
  return sources;
}

test('syncs every local input the Dockerfile copies', async () => {
  const dockerfile = await readFile(new URL('Dockerfile', repoRoot), 'utf8');
  const sources = localCopySources(dockerfile);

  assert.ok(sources.length > 0, 'expected the Dockerfile to copy local inputs');
  for (const source of sources) {
    const normalized = source.replace(/^\.\//, '');
    const covered = RSYNC_SOURCES.some(
      (entry) => normalized === entry || normalized.startsWith(entry + '/')
    );
    assert.ok(
      covered,
      `${source} is read by the Dockerfile but missing from RSYNC_SOURCES`
    );
  }
});

test('ships .dockerignore and skips generated build artifacts', () => {
  const args = buildRsyncArgs('user@example.com', '/opt/sourcelab');

  assert.ok(args.includes('.dockerignore'));
  assert.ok(args.includes('--exclude=tools/unreal-metadata/target/'));
  assert.ok(args.includes('--exclude=apps/web/static/unreal-metadata.wasm'));

  const endOfOptions = args.indexOf('--');
  assert.ok(endOfOptions > 0);
  assert.equal(args[endOfOptions + 1], '.dockerignore');
});

test('quotes remote paths and normalizes trailing slashes', () => {
  assert.equal(shellQuote("/srv/it's"), "'/srv/it'\\''s'");

  const args = buildRsyncArgs('user@example.com', "/srv/source lab/it's///");
  assert.equal(args.at(-1), "user@example.com:'/srv/source lab/it'\\''s/'");
});
