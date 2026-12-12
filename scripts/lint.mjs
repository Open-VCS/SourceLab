#!/usr/bin/env node

import { runChecks } from './run-checks.mjs';

const exitCode = await runChecks('lint', [
  ['go vet', 'go', 'vet', './...'],
  ['biome check', 'npm', '--prefix', 'apps/web', 'run', 'lint'],
], 'All linting passed', 'Some linting failed');

process.exit(exitCode);
