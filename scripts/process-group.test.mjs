import assert from 'node:assert/strict';
import { once } from 'node:events';
import { readFile, mkdtemp, rm } from 'node:fs/promises';
import { createServer } from 'node:http';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { setTimeout as sleep } from 'node:timers/promises';
import { test } from 'node:test';

import { killProcessGroup, spawnProcessGroup, waitForPort } from './process-group.mjs';

async function listen(handler) {
  const server = createServer(handler);
  await new Promise((resolve) => server.listen(0, '127.0.0.1', resolve));
  return server;
}

async function close(server) {
  await new Promise((resolve) => server.close(resolve));
}

test('spawnProcessGroup runs a detached child with the requested environment', async () => {
  const proc = spawnProcessGroup(
    process.execPath,
    ['-e', 'process.exit(process.env.PROBE_VALUE === "ok" ? 0 : 9)'],
    { PROBE_VALUE: 'ok' },
  );

  const [code, signal] = await once(proc, 'exit');
  assert.equal(code, 0);
  assert.equal(signal, null);
  assert.notEqual(proc.pid, process.pid);
});

test('killProcessGroup signals the whole process group', async () => {
  const dir = await mkdtemp(join(tmpdir(), 'process-group-test-'));
  const pidFile = join(dir, 'grandchild.pid');
  const script = `
    const { spawn } = require('node:child_process');
    const { writeFileSync } = require('node:fs');
    const grandchild = spawn(process.execPath, ['-e', 'setInterval(() => {}, 1000)'], {
      stdio: 'ignore',
    });
    writeFileSync(${JSON.stringify(pidFile)}, String(grandchild.pid));
    setInterval(() => {}, 1000);
  `;

  try {
    const proc = spawnProcessGroup(process.execPath, ['-e', script]);

    let grandchildPid = null;
    const deadline = Date.now() + 5000;
    while (grandchildPid === null && Date.now() < deadline) {
      try {
        grandchildPid = Number(await readFile(pidFile, 'utf8'));
      } catch {
        await sleep(20);
      }
    }
    assert.ok(grandchildPid > 0, 'grandchild did not start');

    killProcessGroup(proc);
    const [, signal] = await once(proc, 'exit');
    assert.equal(signal, 'SIGTERM');

    const killDeadline = Date.now() + 2000;
    let grandchildAlive = true;
    while (grandchildAlive && Date.now() < killDeadline) {
      try {
        process.kill(grandchildPid, 0);
        await sleep(20);
      } catch (err) {
        if (err.code !== 'ESRCH') throw err;
        grandchildAlive = false;
      }
    }
    assert.equal(grandchildAlive, false, 'grandchild survived the group signal');
  } finally {
    await rm(dir, { recursive: true, force: true });
  }
});

test('killProcessGroup ignores missing and already-signalled children', () => {
  assert.doesNotThrow(() => killProcessGroup(null));
  assert.doesNotThrow(() => killProcessGroup({ killed: true }));
});

test('waitForPort accepts a custom path and succeeds after transient failures', async () => {
  let requests = 0;
  const server = await listen((req, res) => {
    requests += 1;
    const ready = req.url === '/custom' && requests >= 3;
    res.writeHead(ready ? 200 : 503);
    res.end();
  });
  const { port } = server.address();

  try {
    const ready = await waitForPort(port, { timeoutMs: 2000, path: '/custom', intervalMs: 10 });
    assert.equal(ready, true);
    assert.ok(requests >= 3);
  } finally {
    await close(server);
  }
});

test('waitForPort defaults to /health and reports timeout', async () => {
  const server = await listen((req, res) => {
    res.writeHead(req.url === '/health' ? 200 : 404);
    res.end();
  });
  const { port } = server.address();

  try {
    assert.equal(await waitForPort(port, { timeoutMs: 500, intervalMs: 10 }), true);
  } finally {
    await close(server);
  }

  // The port is closed now, so polling must exhaust the timeout.
  const started = Date.now();
  const ready = await waitForPort(port, { timeoutMs: 150, intervalMs: 10 });
  assert.equal(ready, false);
  assert.ok(Date.now() - started >= 140);
});
