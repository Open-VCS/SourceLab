/**
 * Process-group primitives shared by the development and smoke scripts.
 *
 * Both scripts run child trees (the Go server and the Vite dev server) in
 * their own process group so a single signal reaches the whole tree. Drain
 * and readiness policies stay in the callers; this module only spawns,
 * signals, and polls.
 */

import { spawn } from 'node:child_process';
import { setTimeout as sleep } from 'node:timers/promises';

/**
 * Spawn a command in its own process group, forwarding its output.
 *
 * @param {string} cmd
 * @param {string[]} args
 * @param {Record<string, string>} [env] - extra environment variables
 * @returns {import('node:child_process').ChildProcess}
 */
export function spawnProcessGroup(cmd, args, env = {}) {
  const proc = spawn(cmd, args, {
    detached: true,
    stdio: ['ignore', 'pipe', 'pipe'],
    env: { ...process.env, ...env },
  });
  proc.stdout?.on('data', (d) => process.stdout.write(d));
  proc.stderr?.on('data', (d) => process.stderr.write(d));
  return proc;
}

/**
 * Signal a process group, ignoring processes that already exited.
 *
 * @param {import('node:child_process').ChildProcess | null} proc
 * @param {NodeJS.Signals} [signal]
 */
export function killProcessGroup(proc, signal = 'SIGTERM') {
  if (!proc || proc.killed) return;
  try {
    process.kill(-proc.pid, signal);
  } catch {
    // Process group already gone.
  }
}

/**
 * Poll an HTTP endpoint until it reports success or the deadline passes.
 *
 * @param {string | number} port
 * @param {object} options
 * @param {number} options.timeoutMs
 * @param {string} [options.path] - request path, defaults to '/health'
 * @param {number} [options.intervalMs] - delay between attempts
 * @param {string} [options.host]
 * @returns {Promise<boolean>} whether the endpoint became ready in time
 */
export async function waitForPort(port, {
  timeoutMs,
  path = '/health',
  intervalMs = 200,
  host = '127.0.0.1',
} = {}) {
  const deadline = Date.now() + timeoutMs;
  while (Date.now() < deadline) {
    try {
      const res = await fetch(`http://${host}:${port}${path}`, {
        signal: AbortSignal.timeout(1000),
      });
      if (res.ok) return true;
    } catch {
      // Not accepting requests yet.
    }
    await sleep(intervalMs);
  }
  return false;
}
