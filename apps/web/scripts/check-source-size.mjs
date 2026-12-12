import { execFileSync } from 'node:child_process';
import { readFileSync } from 'node:fs';
import { extname, resolve } from 'node:path';
import { isCliEntry } from './cli-entry.mjs';

const repositoryRoot = resolve(import.meta.dirname, '../../..');

/** @param {string} source */
export function countPureLoc(source) {
  return source
    .replace(/\/\*[\s\S]*?\*\//g, '')
    .split('\n')
    .map((/** @type {string} */ line) => line.replace(/<!--.*?-->/g, '').replace(/\/\/.*$/, '').trim())
    .filter(Boolean).length;
}

export function changedFrontendFiles() {
  const changed = execFileSync('git', ['diff', '--name-only', '-z', 'HEAD', '--', 'apps/web'], { cwd: repositoryRoot, encoding: 'utf8' });
  const untracked = execFileSync('git', ['ls-files', '--others', '--exclude-standard', '-z', '--', 'apps/web'], { cwd: repositoryRoot, encoding: 'utf8' });
  return [...new Set(`${changed}${untracked}`.split('\0').filter((file) => file && ['.ts', '.svelte'].includes(extname(file))))];
}

export function sourceSizeReport(files = changedFrontendFiles()) {
  return files.map((file) => {
    let source;
    try {
      source = readFileSync(resolve(repositoryRoot, file), 'utf8');
    } catch (error) {
      throw new Error(`Unable to read ${file}: ${error instanceof Error ? error.message : String(error)}`);
    }
    return { file, lines: countPureLoc(source) };
  });
}

if (isCliEntry(import.meta.url, process.argv[1])) {
  try {
    const report = sourceSizeReport();
    for (const item of report) console.log(`${item.lines}\t${item.file}`);
    const failures = report.filter((item) => item.lines > 250);
    if (failures.length > 0) throw new Error(`Pure LOC limit exceeded: ${failures.map((item) => item.file).join(', ')}`);
  } catch (error) {
    console.error(error instanceof Error ? error.message : String(error));
    process.exitCode = 1;
  }
}
