#!/usr/bin/env node

/**
 * Run all tests: Rust, frontend, and orchestration.
 * Collects per-test results and prints a summary with failure details at the end.
 */

import { spawn } from 'node:child_process';
import { fileURLToPath } from 'node:url';
import { dirname, join } from 'node:path';

const __dirname = dirname(fileURLToPath(import.meta.url));

function log(msg) { process.stdout.write(`[test] ${msg}\n`); }
function error(msg) { process.stderr.write(`[test] ${msg}\n`); }

function runCapture(cmd, args, opts = {}) {
  return new Promise((resolve) => {
    const proc = spawn(cmd, args, {
      stdio: ['inherit', 'pipe', 'pipe'],
      env: {
        ...process.env,
        FORCE_COLOR: '1',
        CARGO_TERM_COLOR: 'always',
        ...opts.env,
      },
      cwd: opts.cwd,
    });
    let stdout = '';
    let stderr = '';
    proc.stdout.on('data', (d) => { const s = d.toString(); stdout += s; process.stdout.write(d); });
    proc.stderr.on('data', (d) => { const s = d.toString(); stderr += s; process.stderr.write(d); });
    proc.on('close', (code) => resolve({ code: code ?? 1, stdout }));
    proc.on('error', () => resolve({ code: 1, stdout }));
  });
}

/**
 * Parse cargo test output for per-test failures and pass/fail totals.
 *
 * Single-binary output:
 *   test result: ok. 42 passed; 0 failed; ...
 *
 * Workspace output has one summary line per crate/unit — they are summed.
 * Individual test lines: "test <name> ... FAILED"
 */
function parseRust(stdout) {
  const failedTests = [];
  let passed = 0;
  let failed = 0;

  for (const line of stdout.split('\n')) {
    const fm = line.match(/^test (.+?) \.\.\. (FAILED|ok)$/);
    if (fm && fm[2] === 'FAILED') {
      failedTests.push(fm[1]);
    }

    const sm = line.match(/test result: .+? (\d+) passed; (\d+) failed/);
    if (sm) {
      passed += parseInt(sm[1], 10);
      failed += parseInt(sm[2], 10);
    }
  }

  return { passed, failed, failedTests };
}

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
function parseVitest(stdout) {
  const failedTests = [];
  let passed = 0;
  let failed = 0;

  for (const line of stdout.split('\n')) {
    // Failed test lines: "  ✗ test_name (5ms)"  or without duration
    const fm = line.match(/^\s*[✗×✘]\s+(.+?)(?:\s+\([\d.]+ms\))?\s*$/);
    if (fm) {
      failedTests.push(fm[1].trim());
    }

    // Summary: "Tests  X failed | Y passed ..."
    const sm = line.match(/Tests\s+(\d+)\s+failed.*?(\d+)\s+passed/);
    if (sm) {
      failed = parseInt(sm[1], 10);
      passed = parseInt(sm[2], 10);
    }
  }

  return { passed, failed, failedTests };
}

/**
 * Parse Playwright output for per-test failures and counts.
 *
 *   Running 3 tests using 1 worker
 *     ✓ 1 [chromium] › test.spec.ts:3:5 › name (123ms)
 *     ✗ 2 [chromium] › test.spec.ts:8:5 › failing (456ms)
 *     1 failed, 2 passed (3 tests)
 */
function parsePlaywright(stdout) {
  const failedTests = [];
  let passed = 0;
  let failed = 0;

  for (const line of stdout.split('\n')) {
    // "  ✗ 2 [chromium] › path › name (123ms)"
    const fm = line.match(/^\s*[✗×✘]\s+\d+(?:\s+\[.*?\])?\s+›\s+(.+?)(?:\s+\([\d.]+ms\))?$/);
    if (fm) {
      failedTests.push(fm[1].trim());
    } else {
      // Fallback: "  ✗ 2 test description"
      const fm2 = line.match(/^\s*[✗×✘]\s+\d+\s+(.+?)(?:\s+\([\d.]+ms\))?$/);
      if (fm2) {
        failedTests.push(fm2[1].trim());
      }
    }

    // Counts: "1 failed, 2 passed (3 tests)" or "2 passed, 1 failed"
    // Also "  X passed" / "  Y failed" on separate lines
    const pm = line.match(/(\d+)\s+passed/);
    if (pm) passed = Math.max(passed, parseInt(pm[1], 10));
    const fm3 = line.match(/(\d+)\s+failed/);
    if (fm3) failed = Math.max(failed, parseInt(fm3[1], 10));
  }

  return { passed, failed, failedTests };
}

function plural(n, singular) {
  return n === 1 ? singular : `${singular}s`;
}

// ------------- Run all test suites -------------

const suites = [];
let exitCode = 0;

// Rust workspace tests
log('Running Rust tests...');
{
  const { code, stdout } = await runCapture('cargo', [
    'test', '--workspace', '--tests', '--lib',
    '--exclude', 'sourcelab-lore-integration', '--exclude', 'lore-server',
  ]);
  const r = parseRust(stdout);
  suites.push({ label: 'Rust workspace', code, ...r });
  if (r.failed > 0) {
    error(`Rust workspace: ${r.failed} ${plural(r.failed, 'test')} failed`);
    exitCode = 1;
  } else if (code !== 0) {
    error(`Rust workspace process failed (exit ${code})`);
    exitCode = 1;
  }
}

// Lore integration lib tests
log('Running lore-integration lib tests...');
{
  const { code, stdout } = await runCapture('cargo', [
    'test', '-p', 'sourcelab-lore-integration', '--lib',
  ]);
  const r = parseRust(stdout);
  suites.push({ label: 'Lore integration', code, ...r });
  if (r.failed > 0) {
    error(`Lore integration: ${r.failed} ${plural(r.failed, 'test')} failed`);
    exitCode = 1;
  } else if (code !== 0) {
    error(`Lore integration process failed (exit ${code})`);
    exitCode = 1;
  }
}

// Frontend tests (vitest with verbose reporter for per-test output)
log('Running frontend tests...');
{
  const { code, stdout } = await runCapture(
    'npm', ['run', 'test', '--', '--reporter=verbose'],
    { cwd: join(__dirname, '..', 'apps', 'web') },
  );
  const r = parseVitest(stdout);
  suites.push({ label: 'Frontend', code, ...r });
  if (r.failed > 0) {
    error(`Frontend: ${r.failed} ${plural(r.failed, 'test')} failed`);
    exitCode = 1;
  } else if (code !== 0) {
    error(`Frontend process failed (exit ${code})`);
    exitCode = 1;
  }
}

// Playwright e2e tests (preview smoke)
log('Running Playwright e2e tests (preview smoke)...');
{
  const { code, stdout } = await runCapture(
    'npx', ['playwright', 'test', '--project=preview', '--grep', 'landing|production surface'],
    { cwd: join(__dirname, '..', 'apps', 'web') },
  );
  const r = parsePlaywright(stdout);
  suites.push({ label: 'Playwright', code, ...r });
  if (r.failed > 0) {
    error(`Playwright: ${r.failed} ${plural(r.failed, 'test')} failed`);
    exitCode = 1;
  } else if (code !== 0) {
    error(`Playwright process failed (exit ${code})`);
    exitCode = 1;
  }
}

// Orchestration tests (node:test — output parsing not supported, tracked as opaque)
log('Running orchestration tests...');
{
  const { code } = await runCapture('node', [join(__dirname, 'test-dev.mjs')]);
  suites.push({
    label: 'Orchestration',
    code,
    passed: code === 0 ? 'ok' : 'FAIL',
    failed: '—',
    failedTests: [],
  });
  if (code !== 0) {
    error(`Orchestration tests failed (exit ${code})`);
    exitCode = 1;
  }
}

// ------------- Summary -------------

const anyFailures = suites.some(
  (s) => Array.isArray(s.failedTests) && s.failedTests.length > 0,
);

if (anyFailures) {
  log('');
  log('━━━ Failed Tests ━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━');
  for (const s of suites) {
    const ft = s.failedTests;
    if (Array.isArray(ft) && ft.length > 0) {
      log(`\n  ${s.label}:`);
      for (const t of ft) {
        log(`    ✗ ${t}`);
      }
    }
  }
  log('');
}

log('━━━ Summary ━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━');
log('                           Passed    Failed');
log('───────────────────────────────────────────────────────────');

let totalPassed = 0;
let totalFailed = 0;

for (const s of suites) {
  let passedStr;
  let failedStr;
  if (s.passed === 'ok' || s.passed === 'FAIL') {
    passedStr = String(s.passed).padStart(6);
    failedStr = '  —';
  } else {
    passedStr = String(s.passed).padStart(6);
    failedStr = String(s.failed).padStart(6);
    totalPassed += s.passed;
    totalFailed += s.failed;
  }
  log(`${s.label.padEnd(30)} ${passedStr}    ${failedStr}`);
}

log('───────────────────────────────────────────────────────────');
log(
  `${'Total'.padEnd(30)} ${String(totalPassed).padStart(6)}    ${String(totalFailed).padStart(6)}`,
);
log('━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━');

const grandTotal = totalPassed + totalFailed;
if (exitCode === 0) {
  log(`All ${grandTotal} ${plural(grandTotal, 'test')} passed ✓`);
} else {
  log(
    `${totalFailed} ${plural(totalFailed, 'test')} failed out of ${grandTotal} total`,
  );
}

process.exit(exitCode);
