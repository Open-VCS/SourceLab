#!/usr/bin/env node

import { runChecks } from './run-checks.mjs';

const exitCode = await runChecks('check', [
  ['go build', 'go', 'build', './...'],
  ['svelte-check', 'npm', '--prefix', 'apps/web', 'run', 'check'],
], 'All checks passed', 'Some checks failed');

process.exit(exitCode);
