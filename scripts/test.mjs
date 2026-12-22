#!/usr/bin/env node

/** Run test suites and summarize their structured runner reports. */
import { spawn } from 'node:child_process';
import { mkdtemp, readFile, rm } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { createInterface } from 'node:readline';
import { fileURLToPath } from 'node:url';
import { goTestReport, parsePlaywrightReport, parseTearReport, parseVitestReport } from './test-report.mjs';

const root = fileURLToPath(new URL('../', import.meta.url));
const web = join(root, 'apps', 'web');
const log = (message) => process.stdout.write(`[test] ${message}\n`);
const error = (message) => process.stderr.write(`[test] ${message}\n`);

function run(command, args, { cwd = root, env = {}, readLine } = {}) {
  return new Promise((resolve) => {
    const child = spawn(command, args, {
      cwd, env: { ...process.env, FORCE_COLOR: '1', ...env },
      stdio: ['inherit', readLine ? 'pipe' : 'inherit', 'inherit'],
    });
    if (readLine) {
      const output = createInterface({ input: child.stdout, crlfDelay: Infinity });
      output.on('line', (line) => process.stdout.write(readLine(line)));
    }
    child.on('error', (cause) => error(`${command} could not start: ${cause.message}`));
    child.on('close', (code) => resolve(code ?? 1));
  });
}

async function readReport(path, parse) {
  return parse(JSON.parse(await readFile(path, 'utf8')));
}

async function main() {
  if (process.env.SOURCELAB_TEST_UNREAL_FIXTURES || process.env.SOURCELAB_TEST_NODE_CONFLICT_ASSETS || process.env.SOURCELAB_TEST_REQUIRE_UNREAL) {
    throw new Error('External Unreal fixture settings are no longer supported. Unset the legacy fixture variables before running tests.');
  }
  const dir = await mkdtemp(join(tmpdir(), 'sourcelab-test-reports-'));
  try {
    const go = goTestReport();
    const tear = join(dir, 'tear.json');
    const vitest = join(dir, 'vitest.json');
    const browser = join(dir, 'playwright.json');
    const suites = [
      ['Go', 'go', ['test', '-json', './...'], { readLine: go.line }, go.result],
      ['Tear (trials)', 'bash', ['scripts/test-tear-mirror.sh'], { env: { SOURCELAB_TEAR_REPORT: tear } },
        () => readReport(tear, parseTearReport)],
      ['Vitest', 'npm', ['run', 'test', '--', '--reporter=verbose', '--reporter=json', `--outputFile.json=${vitest}`],
        { cwd: web }, () => readReport(vitest, parseVitestReport)],
      ['Playwright', 'npx', ['playwright', 'test', '--project=preview', '--grep', 'landing|production surface', '--reporter=list,json'],
        { cwd: web, env: { PLAYWRIGHT_JSON_OUTPUT_FILE: browser, SOURCELAB_TEST_REQUIRE_UNREAL_WASM: '1' } }, () => readReport(browser, parsePlaywrightReport)],
    ];

    const results = [];
    for (const [label, command, args, options, report] of suites) {
      log(`Running ${label} tests...`);
      const code = await run(command, args, options);
      let counts;
      try { counts = await report(); } catch { /* Report unavailable; the suite still ran. */ }
      if (!counts) error(`${label}: test counts unavailable`);
      if (counts?.partial) error(`${label}: counts include completed cases only`);
      if (code !== 0) error(`${label} tests failed (exit ${code})`);
      results.push({ label, counts, failed: code !== 0 || !counts || counts.failed > 0 || counts.partial });
    }

    if (results.some(({ counts }) => counts?.failedTests.length)) {
      log('━━━ Failed Tests ━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━');
      for (const { label, counts } of results) {
        if (!counts?.failedTests.length) continue;
        log(`  ${label}:`);
        for (const name of counts.failedTests) log(`    ✗ ${name}`);
      }
    }
    const row = (label, ...values) => log(`${label.padEnd(20)}${values.map((value) => String(value).padStart(9)).join('')}`);
    log('━━━ Summary ━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━');
    row('Suite', 'Passed', 'Failed', 'Skipped');
    const totals = { passed: 0, failed: 0, skipped: 0 };
    for (const { label, counts } of results) {
      row(counts?.partial ? `${label} (partial)` : label, counts?.passed ?? '—', counts?.failed ?? '—', counts?.skipped ?? '—');
      for (const key of Object.keys(totals)) totals[key] += counts?.[key] ?? 0;
    }
    row('Counted results', totals.passed, totals.failed, totals.skipped);
    const failed = results.filter((suite) => suite.failed);
    if (!failed.length) log('All test suites passed ✓');
    else log(`Failed suites: ${failed.map((suite) => suite.label).join(', ')}`);
    return Number(failed.length > 0);
  } finally {
    await rm(dir, { recursive: true, force: true });
  }
}

process.exitCode = await main();
