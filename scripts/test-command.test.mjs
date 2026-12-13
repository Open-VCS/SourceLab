import assert from 'node:assert/strict';
import { spawnSync } from 'node:child_process';
import { mkdtempSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { delimiter, join } from 'node:path';
import test from 'node:test';
import { fileURLToPath } from 'node:url';

const runner = fileURLToPath(new URL('./test.mjs', import.meta.url));
const root = fileURLToPath(new URL('../', import.meta.url));

function runTestCommand(t, overrides = {}) {
  const bin = mkdtempSync(join(tmpdir(), 'sourcelab-test-command-'));
  t.after(() => rmSync(bin, { recursive: true, force: true }));
  for (const [tool, script] of Object.entries({
    go: 'exit "${MOCK_GO_EXIT:-0}"',
    bash: 'exit "${MOCK_TEAR_EXIT:-0}"',
    npm: 'printf " Tests 3 passed (3)\\n"',
    npx: 'printf " 2 passed\\n"',
  })) {
    writeFileSync(join(bin, tool), `#!/bin/sh\n${script}\n`, { mode: 0o700 });
  }
  const result = spawnSync(process.execPath, [runner], {
    cwd: root,
    env: { ...process.env, MOCK_GO_EXIT: '0', MOCK_TEAR_EXIT: '0', ...overrides, PATH: `${bin}${delimiter}${process.env.PATH}` },
    encoding: 'utf8',
    timeout: 10_000,
  });
  assert.ifError(result.error);
  return result;
}

test('successful command calls out suites separately from counted tests', (t) => {
  const { status, stdout } = runTestCommand(t);
  assert.equal(status, 0);
  assert.match(stdout, /Counted tests\s+5\s+0/);
  assert.match(stdout, /All test suites passed/);
});

test('failed Go and Tear runs cannot be misreported as zero test failures', (t) => {
  const { status, stdout, stderr } = runTestCommand(t, { MOCK_GO_EXIT: '1', MOCK_TEAR_EXIT: '2' });
  assert.equal(status, 1);
  assert.match(stderr, /Go tests failed \(exit 1\)/);
  assert.match(stderr, /Tear tests failed \(exit 2\)/);
  assert.match(stdout, /Failed suites: Go, Tear/);
  assert.doesNotMatch(stdout, /0 tests failed|All test suites passed/);
});
