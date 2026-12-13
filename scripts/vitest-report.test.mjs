import assert from 'node:assert/strict';
import test from 'node:test';
import { parseVitest } from './vitest-report.mjs';

test('counts the all-passing Vitest summary even when it is colored', () => {
  const output = '\x1b[2m Test Files \x1b[22m 87 passed (87)\n'
    + '\x1b[2m      Tests \x1b[22m\x1b[1m\x1b[32m 818 passed\x1b[39m\x1b[22m (818)\n';
  assert.deepEqual(parseVitest(output), { passed: 818, failed: 0, failedTests: [] });
});

test('counts failures without assuming any test passed', () => {
  const output = ' ✗ suite > refuses a bad value (3ms)\n Tests 1 failed (1)\n';
  assert.deepEqual(parseVitest(output), {
    passed: 0, failed: 1, failedTests: ['suite > refuses a bad value'],
  });
});

test('reports named failures and excludes skipped tests and file totals', () => {
  const output = ' \x1b[31m×\x1b[39m suite > rejects input 2 (3ms)\n'
    + ' Test Files 1 failed | 3 passed (4)\n'
    + '      Tests \x1b[31m1 failed\x1b[39m | 8 passed | 2 skipped (11)\n'
    + 'runtime log: Tests 9 passed\n';
  assert.deepEqual(parseVitest(output), {
    passed: 8, failed: 1, failedTests: ['suite > rejects input 2'],
  });
});
