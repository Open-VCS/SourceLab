import { z } from 'zod';
import { mutationHeaders } from './csrf';
import { requestJson } from './request';
import { repositoryEndpoint } from './repository-endpoint';

export const windowsAttachments = 'windows-attachments-v1' as const;
export const windowsPipelineProtocol = 'windows-dedicated-v1' as const;

const runner = z.object({
  id: z.uuid(), repository_id: z.uuid(), native_repository_id: z.string().regex(/^[a-f0-9]{32}$/),
  branch_id: z.string().regex(/^[a-f0-9]{32}$/), context: z.string(), expires_at: z.number().int().positive(), pull_requests: z.boolean(), pipeline_protocol: z.string().optional(), pipeline_output: z.string().optional(),
});
const registration = runner.extend({ token: z.string().startsWith('sl_runner_') });
export type Runner = z.infer<typeof runner>;

type RegisterRunnerOptions = { repositoryId: string; branch: string; context: string; days: number; pullRequests: boolean; windowsPipeline?: boolean; windowsOutput?: boolean };
type RevokeRunnerOptions = { repositoryId: string; runnerId: string };
type ListRunnerJobsOptions = { repositoryId: string; runnerId: string; signal?: AbortSignal };
type ChangeRunnerJobOptions = { repositoryId: string; runnerId: string; jobId: string; action: 'retry' | 'cancel' };
type RunnerJobOutputOptions = { repositoryId: string; runnerId: string; jobId: string; kind: 'log' | 'artifact' };

const path = (repositoryId: string) => repositoryEndpoint(repositoryId, 'ci-runners');
const jobsPath = (repositoryId: string, runnerId: string) => `${path(repositoryId)}/${encodeURIComponent(runnerId)}/jobs`;

export async function listRunners(repositoryId: string, signal?: AbortSignal) {
  return z.array(runner).parse(await requestJson(path(repositoryId), { cache: 'no-store', signal }));
}
export async function registerRunner({ repositoryId, branch, context, days, pullRequests, windowsPipeline = false, windowsOutput = false }: RegisterRunnerOptions) {
  return registration.parse(await requestJson(path(repositoryId), { method: 'POST', cache: 'no-store', headers: mutationHeaders(),
    body: JSON.stringify({ branch_id: branch, context, expires_in_days: days, pull_requests: !windowsPipeline && pullRequests, ...(windowsPipeline && {pipeline_protocol: windowsPipelineProtocol}), ...(windowsPipeline && windowsOutput && {pipeline_output: windowsAttachments}) }) }));
}
export async function revokeRunner({ repositoryId, runnerId }: RevokeRunnerOptions) {
  await requestJson(`${path(repositoryId)}/${encodeURIComponent(runnerId)}`, { method: 'DELETE', headers: mutationHeaders(), cache: 'no-store' });
}

const job = z.object({
  id: z.uuid(), revision: z.string().regex(/^[a-f0-9]{64}$/),
  branch_id: z.string().regex(/^(?:[a-f0-9]{32})?$/), pull_request_id: z.uuid().optional(),
  state: z.enum(['queued', 'running', 'success', 'failure', 'cancelled']),
  attempts: z.number().int().nonnegative(), created_at: z.number().int().positive(),
  finished_at: z.number().int().nonnegative(), log_available: z.boolean(), artifact_available: z.boolean(),
});
export type RunnerJob = z.infer<typeof job>;
export async function listRunnerJobs({ repositoryId, runnerId, signal }: ListRunnerJobsOptions) {
  return z.array(job).parse(await requestJson(jobsPath(repositoryId, runnerId), { cache: 'no-store', signal }));
}
export async function queueWindowsPipeline({ repositoryId, runnerId, branchId, revision, signal }: ListRunnerJobsOptions & { branchId: string; revision: string }) {
  const receipt = job.pick({ id: true, revision: true, state: true }).parse(await requestJson(jobsPath(repositoryId, runnerId), {
    method: 'POST', cache: 'no-store', headers: mutationHeaders(), signal,
    body: JSON.stringify({ branch_id: branchId, revision }),
  }));
  if (receipt.revision !== revision) throw new Error('The queue returned a different revision. Refresh jobs before continuing.');
  return receipt;
}

export async function changeRunnerJob({ repositoryId, runnerId, jobId, action }: ChangeRunnerJobOptions) {
  await requestJson(`${jobsPath(repositoryId, runnerId)}/${encodeURIComponent(jobId)}/${action}`, { method: 'POST', headers: mutationHeaders(), cache: 'no-store' });
}

export function runnerJobOutputUrl({ repositoryId, runnerId, jobId, kind }: RunnerJobOutputOptions) {
  return `${jobsPath(repositoryId, runnerId)}/${encodeURIComponent(jobId)}/output/${kind}`;
}
