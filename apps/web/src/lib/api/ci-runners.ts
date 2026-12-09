import { z } from 'zod';
import { mutationHeaders } from './csrf';
import { requestJson } from './request';

const runner = z.object({
  id: z.uuid(), repository_id: z.uuid(), native_repository_id: z.string().regex(/^[a-f0-9]{32}$/),
  branch_id: z.string().regex(/^[a-f0-9]{32}$/), context: z.string(), expires_at: z.number().int().positive(), pull_requests: z.boolean(),
});
const registration = runner.extend({ token: z.string().startsWith('sl_runner_') });
export type Runner = z.infer<typeof runner>;
const path = (repo: string) => `/api/v1/repos/${encodeURIComponent(repo)}/ci-runners`;
export async function listRunners(repo: string, signal?: AbortSignal) {
  return z.array(runner).parse(await requestJson(path(repo), { cache: 'no-store', signal }));
}
export async function registerRunner(repo: string, branch: string, context: string, days: number, pullRequests: boolean) {
  return registration.parse(await requestJson(path(repo), { method: 'POST', cache: 'no-store', headers: mutationHeaders(),
    body: JSON.stringify({ branch_id: branch, context, expires_in_days: days, pull_requests: pullRequests }) }));
}
export async function revokeRunner(repo: string, id: string) {
  await requestJson(`${path(repo)}/${encodeURIComponent(id)}`, { method: 'DELETE', headers: mutationHeaders(), cache: 'no-store' });
}

const job = z.object({
  id: z.uuid(), revision: z.string().regex(/^[a-f0-9]{64}$/),
  branch_id: z.string().regex(/^(?:[a-f0-9]{32})?$/), pull_request_id: z.uuid().optional(),
  state: z.enum(['queued', 'running', 'success', 'failure', 'cancelled']),
  attempts: z.number().int().nonnegative(), created_at: z.number().int().positive(),
  finished_at: z.number().int().nonnegative(), log_available: z.boolean(), artifact_available: z.boolean(),
});
export type RunnerJob = z.infer<typeof job>;
const jobsPath = (repo: string, runner: string) => `${path(repo)}/${encodeURIComponent(runner)}/jobs`;
export async function listRunnerJobs(repo: string, runner: string, signal?: AbortSignal) {
  return z.array(job).parse(await requestJson(jobsPath(repo, runner), {cache: 'no-store', signal}));
}
export async function changeRunnerJob(repo: string, runner: string, jobId: string, action: 'retry' | 'cancel') {
  await requestJson(`${jobsPath(repo, runner)}/${encodeURIComponent(jobId)}/${action}`, { method: 'POST', headers: mutationHeaders(), cache: 'no-store' });
}

export function runnerJobOutputUrl(repo: string, runner: string, jobId: string, kind: 'log' | 'artifact') {
  return `${jobsPath(repo, runner)}/${encodeURIComponent(jobId)}/output/${kind}`;
}
