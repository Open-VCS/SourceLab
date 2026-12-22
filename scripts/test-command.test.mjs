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
    go: `test "$1 $2 $3" = "test -json ./..." || exit 2
printf '%s\\n' '{"Action":"start","Package":"sl/example"}' '{"Action":"pass","Package":"sl/example","Test":"TestReady"}'
if [ "${'$'}{MOCK_GO_EXIT:-0}" = "0" ]; then
  printf '%s\\n' '{"Action":"skip","Package":"sl/example","Test":"TestNeedsLore"}' '{"Action":"pass","Package":"sl/example"}'
else
  printf '%s\\n' '{"Action":"build-fail","ImportPath":"sl/another"}' '{"Action":"fail","Package":"sl/another","FailedBuild":"sl/another"}'
fi
exit "$MOCK_GO_EXIT"`,
    bash: `if [ "$MOCK_TEAR_EXIT" = "0" ]; then
  printf '%s\\n' '{"operation":"test","testId":"mirror-queue","runs":4,"passed":4,"failedRuns":0,"maskedBugs":{"known":1}}' > "$SOURCELAB_TEAR_REPORT"
fi
exit "$MOCK_TEAR_EXIT"`,
    npm: `for arg in "$@"; do case "$arg" in --outputFile.json=*) out="${'$'}{arg#*=}";; esac; done
test -n "$out" || exit 2
printf '%s\\n' ' { "numPassedTests": 5, "numFailedTests": 0, "numPendingTests": 2, "numTodoTests": 1, "numTotalTests": 8, "testResults": [] }' > "$out"`,
    npx: `test "$SOURCELAB_TEST_REQUIRE_UNREAL_WASM" = "1" || exit 2
if [ "$MOCK_PLAYWRIGHT_EXIT" = "0" ]; then
  printf '%s\\n' '{"stats":{"expected":2,"unexpected":0,"skipped":3,"flaky":1},"suites":[]}' > "$PLAYWRIGHT_JSON_OUTPUT_FILE"
else
  printf '%s\\n' '{"stats":{"expected":2,"unexpected":1,"skipped":3,"flaky":0},"suites":[{"title":"setup.spec.ts","specs":[{"title":"loads","tests":[{"projectName":"preview","status":"unexpected"}]}]}]}' > "$PLAYWRIGHT_JSON_OUTPUT_FILE"
fi
exit "$MOCK_PLAYWRIGHT_EXIT"`,
  })) writeFileSync(join(bin, tool), `#!/bin/sh\n${script}\n`, { mode: 0o700 });
  const result = spawnSync(process.execPath, [runner], {
    cwd: root,
    env: {
      ...process.env, MOCK_GO_EXIT: '0', MOCK_TEAR_EXIT: '0', MOCK_PLAYWRIGHT_EXIT: '0',
      ...overrides, PATH: `${bin}${delimiter}${process.env.PATH}`,
    },
    encoding: 'utf8',
    timeout: 10_000,
  });
  assert.ifError(result.error);
  return result;
}

test('test command reports exact passed, failed and skipped counts for each suite', (t) => {
  const { status, stdout } = runTestCommand(t);
  assert.equal(status, 0);
  assert.match(stdout, /Go\s+1\s+0\s+1/);
  assert.match(stdout, /Tear \(trials\)\s+3\s+0\s+1/);
  assert.match(stdout, /Vitest\s+5\s+0\s+3/);
  assert.match(stdout, /Playwright\s+3\s+0\s+3/);
  assert.match(stdout, /Counted results\s+12\s+0\s+8/);
  assert.match(stdout, /All test suites passed/);
});

test('partial and missing reports are not reported as zero completed tests', (t) => {
  const { status, stdout, stderr } = runTestCommand(t, { MOCK_GO_EXIT: '1', MOCK_TEAR_EXIT: '2', MOCK_PLAYWRIGHT_EXIT: '1' });
  assert.equal(status, 1);
  assert.match(stderr, /Go: counts include completed cases only/);
  assert.match(stderr, /Tear \(trials\): test counts unavailable/);
  assert.match(stdout, /Tear \(trials\)\s+—\s+—\s+—/);
  assert.match(stdout, /\[preview\] setup\.spec\.ts › loads/);
  assert.match(stdout, /Failed suites: Go, Tear \(trials\), Playwright/);
  assert.doesNotMatch(stdout, /All test suites passed/);
});


test('rejects old external Unreal fixture settings before starting any suite', (t) => {
  for (const key of ['SOURCELAB_TEST_UNREAL_FIXTURES', 'SOURCELAB_TEST_NODE_CONFLICT_ASSETS', 'SOURCELAB_TEST_REQUIRE_UNREAL']) {
    const { status, stdout, stderr } = runTestCommand(t, { [key]: 'retired' });
    assert.notEqual(status, 0);
    assert.match(stderr, /External Unreal fixture settings are no longer supported/);
    assert.doesNotMatch(stdout, /Running Go tests/);
  }
});
