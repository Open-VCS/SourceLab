import { execFileSync } from 'node:child_process';
import { isCliEntry } from './cli-entry.mjs';

export const categories = ['performance', 'accessibility', 'best-practices', 'seo'];

/**
 * Resolve the audit runner without assuming a machine-specific install path.
 * Set `LIGHTHOUSE_AUDIT_SCRIPT` to the runner script to use.
 * @param {string | undefined} [auditScript]
 */
export function resolveAuditScript(auditScript = process.env.LIGHTHOUSE_AUDIT_SCRIPT) {
  if (typeof auditScript !== 'string' || auditScript.length === 0) {
    throw new Error('LIGHTHOUSE_AUDIT_SCRIPT must point to the lighthouse audit runner script');
  }
  return auditScript;
}

/** @param {Record<string, number | undefined> | undefined} scores */
function validScores(scores) {
  if (!scores || Object.keys(scores).length !== categories.length) return false;
  return categories.every((category) => {
    const score = scores[category];
    return typeof score === 'number' && Number.isInteger(score) && score >= 0 && score <= 100;
  });
}

/** @param {string} output */
export function parseLighthouseScores(output) {
  try {
    const parsed = JSON.parse(output);
    if (validScores(parsed.scores)) return parsed.scores;
    throw new Error('Lighthouse JSON did not contain exactly four valid category scores');
  } catch (error) {
    // The official runner emits a table, so continue with its machine-readable rows.
    if (!(error instanceof SyntaxError)) throw error;
  }
  const scores = Object.fromEntries(categories.map((category) => [category, Number.NaN]));
  for (const category of categories) {
    const escaped = category.replace('-', '[ -]');
    const matches = [...output.matchAll(new RegExp(`${escaped}[^\\d]*(\\d{1,3})`, 'gi'))];
    const score = matches[0]?.[1];
    if (matches.length === 1 && score !== undefined) scores[category] = Number(score);
  }
  if (!validScores(scores)) throw new Error('Lighthouse output did not contain exactly four valid category scores');
  return scores;
}

/** @param {number[]} values */
export function median(values) {
  if (values.length === 0) throw new Error('Cannot calculate a median without runs');
  const sorted = [...values].sort((a, b) => a - b);
  return sorted[Math.floor(sorted.length / 2)];
}

/** @param {string} url @param {'mobile'|'desktop'} preset @param {string} [auditScript] */
export function runAudit(url, preset, auditScript) {
  const audit = resolveAuditScript(auditScript);
  const flag = preset === 'mobile' ? '--mobile-only' : '--desktop-only';
  const output = execFileSync('uv', ['run', audit, url, '--threshold', '100', flag], {
    env: { ...process.env, NO_COLOR: '1' },
    encoding: 'utf8',
    stdio: ['ignore', 'pipe', 'pipe'],
  });
  return parseLighthouseScores(output);
}

/** @param {string} url @param {'mobile'|'desktop'} preset @param {number} runs @param {(url: string, preset: 'mobile'|'desktop') => Record<string, number>} runner */
export function collectAuditScores(url, preset, runs, runner = runAudit) {
  if (!Number.isInteger(runs) || runs < 1) throw new Error('Runs must be a positive integer');
  const results = Array.from({ length: runs }, () => runner(url, preset));
  return Object.fromEntries(categories.map((category) => [category, median(results.map((result) => {
    const score = result[category];
    if (typeof score !== 'number') throw new Error(`Audit result is missing ${category}`);
    return score;
  }))]));
}

/** @param {Record<string, number | undefined>} scores @param {number} [threshold] */
export function assertPassingScores(scores, threshold = 100) {
  if (!validScores(scores) || Object.values(scores).some((score) => typeof score !== 'number' || score < threshold)) throw new Error(`Lighthouse scores must include four categories at or above ${threshold}`);
  return scores;
}

if (isCliEntry(import.meta.url, process.argv[1])) {
  const [routesArg = '/', runsArg = '3'] = process.argv.slice(2);
  const runs = Number(runsArg);
  if (!Number.isInteger(runs) || runs < 1) throw new Error('Runs must be a positive integer');
  resolveAuditScript();
  for (const route of routesArg.split(',')) {
    for (const preset of /** @type {const} */ (['mobile', 'desktop'])) {
      const scores = collectAuditScores(route, preset, runs);
      assertPassingScores(scores);
      console.log(JSON.stringify({ route, preset, scores }));
    }
  }
}
