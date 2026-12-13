import { stripVTControlCharacters } from 'node:util';

/**
 * Parse vitest output for per-test failures and pass/fail totals.
 *
 * With --reporter=verbose each test gets a line:
 *   ✓ suite > test (2ms)
 *   ✗ suite > failing test (3ms)
 *
 * Summary:
 *   Tests  2 failed | 5 passed (7 tests)
 */
export function parseVitest(stdout) {
  const failedTests = [];
  let passed = 0;
  let failed = 0;

  for (const line of stripVTControlCharacters(stdout).split('\n')) {
    const fm = line.match(/^\s*[✗×✘]\s+(.+?)(?:\s+\([\d.]+ms\))?\s*$/);
    if (fm) {
      failedTests.push(fm[1].trim());
    }

    const summary = line.match(/^\s*Tests\s+(.+)$/);
    if (summary) {
      failed = Number(summary[1].match(/(\d+)\s+failed\b/)?.[1] ?? 0);
      passed = Number(summary[1].match(/(\d+)\s+passed\b/)?.[1] ?? 0);
    }
  }

  return { passed, failed, failedTests };
}

