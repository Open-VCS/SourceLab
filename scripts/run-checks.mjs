import { spawn } from 'node:child_process';

export async function runChecks(label, commands, successMessage, failureMessage) {
  const log = (message) => process.stdout.write(`[${label}] ${message}\n`);
  const error = (message) => process.stderr.write(`[${label}] ${message}\n`);
  let exitCode = 0;

  for (const [name, command, ...args] of commands) {
    log(`Running ${name}...`);
    const code = await new Promise((resolve) => {
      const child = spawn(command, args, { stdio: 'inherit' });
      child.on('close', (code) => resolve(code ?? 1));
      child.on('error', () => resolve(1));
    });
    if (code !== 0) {
      error(`${name} failed (exit ${code})`);
      exitCode = 1;
    }
  }

  if (exitCode === 0) log(successMessage);
  else error(failureMessage);
  return exitCode;
}
