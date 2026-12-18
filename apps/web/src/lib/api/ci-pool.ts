import { z } from 'zod';
import { mutationHeaders } from './csrf';
import { requestErrorWithStatus, requestJson, requestResponse } from './request';
import { repositoryEndpoint } from './repository-endpoint';
import { runnerExecutor, runnerTagsSchema, type RunnerExecutor } from './shared-ci';

const nativeId = z.string().regex(/^[a-f0-9]{32}$/).refine((value) => /[1-9a-f]/.test(value));
const revision = z.string().regex(/^[a-f0-9]{64}$/).refine((value) => /[1-9a-f]/.test(value));
const epochSeconds = z.number().int().min(0).max(253402300799);
const runner = z.object({
  id: z.uuid(),
  repository_id: z.uuid(),
  native_repository_id: nativeId,
  name: z.string().min(1).max(80),
  expires_at: epochSeconds,
});
const registeredRunner = runner.extend({ token: z.string().startsWith('sl_pool_runner_').max(256) });
const pipeline = z.object({
  id: z.uuid(),
  repository_id: z.uuid(),
  branch_id: nativeId,
  revision,
  state: z.enum(['queued', 'running', 'success', 'failure', 'cancelled']),
  attempts: z.number().int().nonnegative(),
  created_at: epochSeconds,
  finished_at: epochSeconds,
  runner_id: z.uuid().optional(),
  retry_of: z.uuid().optional(),
  executor: runnerExecutor.optional(),
  parallel: z.boolean().optional(),
  approval_required: z.boolean().optional(),
  admission_hold: z.enum(['approval_required', 'cache_required', 'missing_queue_actor', 'verification_pending']).optional(),
  cache: z.boolean().optional(),
});
export type ProjectRunner = z.infer<typeof runner>;
export type RegisteredProjectRunner = z.infer<typeof registeredRunner>;
export type ManualPipeline = z.infer<typeof pipeline>;

type RegisterProjectRunnerOptions = { repositoryId: string; name: string; days: number; signal?: AbortSignal };
type RevokeProjectRunnerOptions = { repositoryId: string; runnerId: string; signal?: AbortSignal };
type QueueManualPipelineOptions = {
  repositoryId: string;
  branchId: string;
  pin: string;
  signal?: AbortSignal;
  tags?: readonly string[];
  executor?: RunnerExecutor;
  parallel?: boolean;
  approvalPlanSHA256?: string;
  cache?: boolean;
};
type CancelManualPipelineOptions = { repositoryId: string; runId: string; signal?: AbortSignal };

const runners = (repositoryId: string) => repositoryEndpoint(repositoryId, 'ci-pool-runners');
const pipelines = (repositoryId: string) => repositoryEndpoint(repositoryId, 'ci-pipelines');

function assertRepository<T extends { repository_id: string }>(repositoryId: string, row: T): T {
  if (row.repository_id !== repositoryId) throw new Error('The CI response did not match this repository.');
  return row;
}

type PipelinePin = { branch: string; pin: string };
export function isPipelinePin({ branch, pin }: PipelinePin): boolean {
  return nativeId.safeParse(branch).success && revision.safeParse(pin).success;
}

export async function fetchProjectRunners(repositoryId: string, signal?: AbortSignal) {
  const result = z.array(runner).max(32).parse(await requestJson(runners(repositoryId), { cache: 'no-store', signal }));
  return result.map((row) => assertRepository(repositoryId, row));
}

export async function registerProjectRunner({ repositoryId, name, days, signal }: RegisterProjectRunnerOptions) {
  const parsed = registeredRunner.parse(await requestJson(runners(repositoryId), {
    method: 'POST', cache: 'no-store', signal, headers: mutationHeaders(),
    body: JSON.stringify({ name, expires_in_days: days }),
  }));
  return assertRepository(repositoryId, parsed);
}

export async function revokeProjectRunner({ repositoryId, runnerId, signal }: RevokeProjectRunnerOptions) {
  await requestJson(`${runners(repositoryId)}/${encodeURIComponent(runnerId)}`, {
    method: 'DELETE', cache: 'no-store', signal, headers: mutationHeaders(),
  });
}

export async function fetchManualPipelineHistory(repositoryId: string, before: string, signal?: AbortSignal) {
  const params = new URLSearchParams();
  if (before) params.set('before', before);
  const query = params.size ? `?${params}` : '';
  const result = z.object({
    items: z.array(pipeline).max(30),
    next_before: z.string().min(1).max(72).optional(),
    dispatch_paused: z.boolean().optional(),
  }).parse(await requestJson(`${repositoryEndpoint(repositoryId, 'ci-pipeline-history')}${query}`, { cache: 'no-store', signal }));
  return { ...result, items: result.items.map((row) => assertRepository(repositoryId, row)) };
}

export async function queueManualPipeline({ repositoryId, branchId, pin, signal, tags = [], executor, parallel = false, cache = false, approvalPlanSHA256 }: QueueManualPipelineOptions) {
  if (!isPipelinePin({ branch: branchId, pin })) throw new Error('Choose an exact Lore branch and revision.');
  const requiredTags = runnerTagsSchema.parse(tags);
  if (cache && !parallel) throw new Error('Pipeline caches require parallel jobs.');
  if (parallel && executor && executor !== 'docker') throw new Error('Parallel jobs require Docker.');
  if (approvalPlanSHA256 && (!parallel || !revision.safeParse(approvalPlanSHA256).success)) throw new Error('Preview the deployment plan and select parallel Docker jobs.');
  const expectedExecutor = parallel ? 'docker' : executor;
  const parsed = pipeline.parse(await requestJson(pipelines(repositoryId), {
    method: 'POST', cache: 'no-store', signal, headers: mutationHeaders(),
    body: JSON.stringify({ branch_id: branchId, revision: pin, ...(requiredTags.length ? { tags: requiredTags } : {}), ...(expectedExecutor ? { executor: expectedExecutor } : {}), ...(parallel ? { parallel: true } : {}), ...(cache ? { cache: true } : {}), ...(approvalPlanSHA256 ? { approval_plan_sha256: approvalPlanSHA256 } : {}) }),
  }));
  if (parsed.branch_id !== branchId || parsed.revision !== pin || parsed.executor !== expectedExecutor || Boolean(parsed.parallel) !== parallel || Boolean(parsed.cache) !== cache || Boolean(parsed.approval_required) !== Boolean(approvalPlanSHA256)) throw new Error('The queued run did not match the selected revision or execution mode.');
  return assertRepository(repositoryId, parsed);
}

export async function cancelManualPipeline({ repositoryId, runId, signal }: CancelManualPipelineOptions) {
  const result = pipeline.parse(await requestJson(`${pipelines(repositoryId)}/${encodeURIComponent(runId)}/cancel`, {
    method: 'POST', cache: 'no-store', signal, headers: mutationHeaders(),
  }));
  if (result.id !== runId || result.state !== 'cancelled' || !result.finished_at) {
    throw new Error('The CI response did not confirm cancellation of this pipeline.');
  }
  return assertRepository(repositoryId, result);
}

export async function retryManualPipeline(original: ManualPipeline, signal?: AbortSignal) {
  const repo = original.repository_id;
  const result = pipeline.parse(await requestJson(`${pipelines(repo)}/${encodeURIComponent(original.id)}/retry`, {
    method: 'POST', cache: 'no-store', signal, headers: mutationHeaders(),
  }));
  if (result.retry_of !== original.id || result.id === original.id || result.branch_id !== original.branch_id ||
      result.revision !== original.revision || result.executor !== original.executor || Boolean(result.parallel) !== Boolean(original.parallel) || Boolean(result.cache) !== Boolean(original.cache) ||
      (result.state !== 'queued' && result.state !== 'running')) {
    throw new Error('The retry did not match the original pipeline revision and executor.');
  }
  return assertRepository(repo, result);
}

const dagJob = z.object({
  name: z.string().regex(/^[a-zA-Z][a-zA-Z0-9_-]{0,31}$/),
  stage: z.number().int().min(0).max(7),
  stage_name: z.string().regex(/^[a-zA-Z][a-zA-Z0-9_-]{0,31}$/).optional(),
  needs: z.array(z.string().regex(/^[a-zA-Z][a-zA-Z0-9_-]{0,31}$/)).max(15).optional(),
  state: z.enum(['queued', 'awaiting_approval', 'running', 'passed', 'failed', 'skipped', 'cancelled']),
  attempts: z.number().int().min(0).max(3),
  requires_approval: z.boolean().optional(),
  deployment_target: z.object({ name: z.string().min(1), frozen: z.boolean(), prior_approval_invalid: z.boolean().optional() }).optional(),
  approval: z.object({ id: z.uuid(), expires_at: epochSeconds }).optional(),
  cache_enabled: z.boolean().optional(),
  log_available: z.boolean().optional(),
  artifact_available: z.boolean().optional(),
  live_log_available: z.boolean().optional(),
});
export type PipelineJobState = z.infer<typeof dagJob>;

const approvalContextSchema = z.object({
  branch_id: nativeId, revision, plan_sha256: revision, queued_by_you: z.boolean(), can_approve: z.boolean(),
});
export type PipelineApprovalContext = z.infer<typeof approvalContextSchema>;

export async function fetchPipelineJobDetails(repo: string, runId: string, signal?: AbortSignal) {
  const result = z.object({ id: z.uuid(), jobs: z.array(dagJob).min(1).max(16), approval_context: approvalContextSchema.optional() })
    .parse(await requestJson(`${pipelines(repo)}/${encodeURIComponent(runId)}/jobs`, { cache: 'no-store', signal, createError: requestErrorWithStatus }));
  if (result.id !== runId) throw new Error('Job status did not match this pipeline.');
  return result;
}

// Preserve the jobs-only contract for callers who do not show approvals.
export async function fetchPipelineJobs(repo: string, runId: string, signal?: AbortSignal) {
  return (await fetchPipelineJobDetails(repo, runId, signal)).jobs;
}

export async function changePipelineApproval(repo: string, runId: string, job: string, context: PipelineApprovalContext,
  revoke: string | undefined, signal: AbortSignal): Promise<void> {
  const endpoint = `${pipelines(repo)}/${encodeURIComponent(runId)}/jobs/${encodeURIComponent(job)}/approval`;
  const response = await requestJson(revoke ? `${endpoint}/${encodeURIComponent(revoke)}` : endpoint, {
    method: revoke ? 'DELETE' : 'PUT', cache: 'no-store', signal, headers: mutationHeaders(),
    body: revoke ? undefined : JSON.stringify({ branch_id: context.branch_id, revision: context.revision, plan_sha256: context.plan_sha256 }),
  });
  if (!revoke) z.object({ approval_id: z.uuid(), expires_at: epochSeconds }).parse(response);
}

export function pipelineJobOutputHref(repo: string, runId: string, name: string, kind: 'log' | 'artifact' | 'live-log'): string {
  return `${pipelines(repo)}/${encodeURIComponent(runId)}/jobs/${encodeURIComponent(name)}/output/${kind}`;
}

export async function fetchPipelineLiveJobLog(repo: string, runId: string, name: string, signal?: AbortSignal): Promise<string> {
  const response = await requestResponse(pipelineJobOutputHref(repo, runId, name, 'live-log'), { cache: 'no-store', signal, redirect: 'error' });
  if (!response.ok) throw new Error(response.status === 404 ? 'Live log unavailable.' : 'Could not read the live job log.');
  return response.text();
}
