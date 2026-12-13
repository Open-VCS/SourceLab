import assert from 'node:assert/strict';
import test from 'node:test';
import { goTestReport, parsePlaywrightReport, parseTearReport, parseVitestReport } from './test-report.mjs';

test('Go counts named outcomes, not package aggregate records', () => {
  const report = goTestReport();
  for (const [Action, Test] of [
    ['start'], ['run', 'TestParent'], ['run', 'TestParent/subtest'], ['pass', 'TestParent/subtest'],
    ['pass', 'TestParent'], ['skip', 'TestSkipped'], ['fail', 'TestFailed'], ['fail'],
  ]) report.line(JSON.stringify({ Action, Package: 'sl/example', Test }));
  assert.deepEqual(report.result(), { passed: 2, failed: 1, skipped: 1, failedTests: ['sl/example: TestFailed'], partial: false });
  assert.equal(report.line(JSON.stringify({ Action: 'output', Output: 'child output\n' })), 'child output\n');
});

test('Go records build errors and interrupted named tests as partial, not skipped', () => {
  const report = goTestReport();
  assert.equal(report.result(), null);
  report.line('{"Action":"start","Package":"sl"}');
  report.line('{"Action":"run","Package":"sl","Test":"TestInProgress"}');
  report.line('{"Action":"build-fail","ImportPath":"sl/build"}');
  assert.deepEqual(report.result(), { passed: 0, failed: 0, skipped: 0, failedTests: [], partial: true });
});

test('Tear excludes both masked trials and trials not started after a failure from passed', () => {
  assert.deepEqual(parseTearReport({
    operation: 'test', testId: 'mirror-queue', runs: 12, passed: 11, failedRuns: 1, maskedBugs: { known: 2 },
  }), { passed: 9, failed: 1, skipped: 2, failedTests: ['mirror-queue'] });
  assert.throws(() => parseTearReport({
    operation: 'test', testId: 'mirror-queue', runs: 12, passed: 11, failedRuns: 1, maskedBugs: { bad: 12 },
  }), /invalid test count/);
});

test('Vitest separates skipped and todo cases from test-file results', () => {
  assert.deepEqual(parseVitestReport({
    numPassedTestSuites: 3, numPassedTests: 8, numFailedTests: 1, numPendingTests: 2, numTodoTests: 1, numTotalTests: 12,
    testResults: [{ assertionResults: [{ status: 'failed', fullName: 'suite rejects input' }] }],
  }), { passed: 8, failed: 1, skipped: 3, failedTests: ['suite rejects input'] });
});

test('Playwright reports final cases once across retries, with flaky passing cases counted as passed', () => {
  assert.deepEqual(parsePlaywrightReport({
    stats: { expected: 3, unexpected: 1, skipped: 2, flaky: 1 },
    suites: [{ title: 'scenario.spec.ts', suites: [{ title: 'navigation', specs: [
      { title: 'has links', tests: [{ status: 'unexpected', projectName: 'preview' }] },
      { title: 'eventually loads', tests: [{ status: 'flaky', projectName: 'preview' }] },
    ] }] }],
  }), { passed: 4, failed: 1, skipped: 2, failedTests: ['[preview] scenario.spec.ts › navigation › has links'] });
});

test('Vitest counts pass-only and failure-only runs without depending on terminal formatting', () => {
  assert.deepEqual(parseVitestReport({
    numPassedTests: 818, numFailedTests: 0, numPendingTests: 0, numTodoTests: 0, numTotalTests: 818,
    testResults: [],
  }), { passed: 818, failed: 0, skipped: 0, failedTests: [] });
  assert.deepEqual(parseVitestReport({
    numPassedTests: 0, numFailedTests: 1, numPendingTests: 0, numTodoTests: 0, numTotalTests: 1,
    testResults: [{ assertionResults: [{ status: 'failed', fullName: 'suite refuses a bad value' }] }],
  }), { passed: 0, failed: 1, skipped: 0, failedTests: ['suite refuses a bad value'] });
});
