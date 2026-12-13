function count(value) {
  if (!Number.isSafeInteger(value) || value < 0) throw new Error('invalid test count');
  return value;
}

function tally(passed, failed, skipped, failedTests) {
  return { passed: count(passed), failed: count(failed), skipped: count(skipped), failedTests };
}

// A Go package result aggregates its tests. Count only named test and
// subtest outcomes, including examples, never the package/build rows.
export function goTestReport() {
  const parsed = { passed: 0, failed: 0, skipped: 0, failedTests: [] };
  const pending = new Set();
  let hasReport = false;
  let buildFailed = false;
  return {
    line(line) {
      let event;
      try { event = JSON.parse(line); } catch { return line + '\n'; }
      if (!event || !event.Action) return line + '\n';
      const { Action, Package, Test, Output } = event;
      if (Action === 'build-fail' || event.FailedBuild) buildFailed = true;
      if (Action === 'start' || (!Test && ['pass', 'fail', 'skip'].includes(Action) && Package)) hasReport = true;
      if (Test) {
        const name = `${Package}: ${Test}`;
        if (Action === 'run') pending.add(name);
        if (Action === 'pass' || Action === 'fail' || Action === 'skip') {
          pending.delete(name);
          if (Action === 'pass') parsed.passed++;
          if (Action === 'fail') {
            parsed.failed++;
            parsed.failedTests.push(name);
          }
          if (Action === 'skip') parsed.skipped++;
        }
      }
      return typeof Output === 'string' ? Output : '';
    },
    result() {
      return hasReport ? { ...parsed, partial: buildFailed || pending.size > 0 } : null;
    },
  };
}

export function parseTearReport(report) {
  if (report.operation !== 'test' || typeof report.testId !== 'string') throw new Error('missing Tear trial results');
  const masked = Object.values(report.maskedBugs).reduce((sum, trials) => sum + count(trials), 0);
  const { passed, failedRuns, runs } = report;
  if (count(runs) !== count(passed) + count(failedRuns)) throw new Error('inconsistent Tear trial results');
  // Tear classifies a trial stopped by knownBug() as passed in its report.
  // Show it separately here. Unattempted trials after a failure aren't skips.
  return tally(passed - masked, failedRuns, masked, failedRuns ? [report.testId] : []);
}

export function parsePlaywrightReport({ stats, suites }) {
  const failedTests = [];
  function collect(items, path = []) {
    for (const suite of items) {
      const next = suite.title ? [...path, suite.title] : path;
      for (const spec of suite.specs ?? []) {
        for (const item of spec.tests) {
          if (item.status === 'unexpected') {
            const name = [...next, spec.title].join(' › ');
            failedTests.push(`${item.projectName ? `[${item.projectName}] ` : ''}${name}`);
          }
        }
      }
      collect(suite.suites ?? [], next);
    }
  }
  collect(suites);
  // Final outcomes, not individual attempts. A flaky case passed on retry.
  return tally(count(stats.expected) + count(stats.flaky), stats.unexpected, stats.skipped, failedTests);
}

export function parseVitestReport(report) {
  const failedTests = report.testResults.flatMap((file) => file.assertionResults
    .filter((item) => item.status === 'failed')
    .map((item) => item.fullName));
  const passed = count(report.numPassedTests);
  const failed = count(report.numFailedTests);
  const skipped = count(report.numPendingTests) + count(report.numTodoTests);
  if (passed + failed + skipped !== count(report.numTotalTests)) throw new Error('inconsistent Vitest test counts');
  return tally(passed, failed, skipped, failedTests);
}
