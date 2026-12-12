import assert from 'node:assert/strict';
import { spawnSync } from 'node:child_process';
import { test } from 'node:test';

test('reports a failed command and still runs the remaining checks', () => {
  const runner = new URL('./run-checks.mjs', import.meta.url).href;
  const result = spawnSync(process.execPath, ['--input-type=module', '-e', `
    import { runChecks } from ${JSON.stringify(runner)};
    process.exitCode = await runChecks('probe', [
      ['first', process.execPath, '-e', 'process.exit(7)'],
      ['second', process.execPath, '-e', ''],
    ], 'passed', 'failed');
  `], { encoding: 'utf8' });

  assert.equal(result.status, 1);
  assert.equal(result.stdout, '[probe] Running first...\n[probe] Running second...\n');
  assert.equal(result.stderr, '[probe] first failed (exit 7)\n[probe] failed\n');
});
