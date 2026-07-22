import { execFileSync } from 'node:child_process';

export const categories = ['performance', 'accessibility', 'best-practices', 'seo'];
const audit = '/home/jordon/.cache/opencode/packages/oh-my-openagent@latest/node_modules/oh-my-openagent/dist/skills/frontend/scripts/perfection/lighthouse-audit.py';

/** @param {string} output */
export function parseLighthouseScores(output) {
  try {
    const parsed = JSON.parse(output);
    if (parsed.scores && categories.every((category) => typeof parsed.scores[category] === 'number')) return parsed.scores;
  } catch {
    // The official runner emits a table, so continue with its machine-readable rows.
  }
  const scores = Object.fromEntries(categories.map((category) => [category, Number.NaN]));
  for (const category of categories) {
    const match = output.match(new RegExp(`${category.replace('-', '[ -]')}[^\\d]*(\\d{1,3})`, 'i'));
    if (match) scores[category] = Number(match[1]);
  }
  if (Object.values(scores).some((score) => !Number.isFinite(score))) throw new Error('Lighthouse output did not contain exactly four category scores');
  return scores;
}

/** @param {number[]} values */
export function median(values) {
  if (values.length === 0) throw new Error('Cannot calculate a median without runs');
  const sorted = [...values].sort((a, b) => a - b);
  return sorted[Math.floor(sorted.length / 2)];
}

/** @param {string} url @param {'mobile'|'desktop'} preset */
export function runAudit(url, preset) {
  const flag = preset === 'mobile' ? '--mobile-only' : '--desktop-only';
  const output = execFileSync('uv', ['run', audit, url, '--threshold', '100', flag], {
    env: { ...process.env, NO_COLOR: '1' },
    encoding: 'utf8',
    stdio: ['ignore', 'pipe', 'pipe'],
  });
  return parseLighthouseScores(output);
}

if (import.meta.url === `file://${process.argv[1]}`) {
  const [routesArg = '/', runsArg = '3'] = process.argv.slice(2);
  const runs = Number(runsArg);
  if (!Number.isInteger(runs) || runs < 1) throw new Error('Runs must be a positive integer');
  for (const route of routesArg.split(',')) {
    for (const preset of /** @type {const} */ (['mobile', 'desktop'])) {
      const scores = Object.fromEntries(categories.map((category) => [category, median(Array.from({ length: runs }, () => runAudit(route, preset)[category]))]));
      if (Object.values(scores).some((score) => score !== 100)) throw new Error(`${preset} ${route} did not reach four 100 scores`);
      console.log(JSON.stringify({ route, preset, scores }));
    }
  }
}
