import { z } from 'zod';
import { mutationHeaders } from './csrf';
import { requestJson } from './request';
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
  executor: runnerExecutor.optional(),
});
export type ProjectRunner = z.infer<typeof runner>;
export type RegisteredProjectRunner = z.infer<typeof registeredRunner>;
export type ManualPipeline = z.infer<typeof pipeline>;
const repoAPI = (repositoryId: string) => `/api/v1/repos/${encodeURIComponent(repositoryId)}`;
const runners = (repositoryId: string) => `${repoAPI(repositoryId)}/ci-pool-runners`;
const pipelines = (repositoryId: string) => `${repoAPI(repositoryId)}/ci-pipelines`;

function assertRepository<T extends { repository_id: string }>(repositoryId: string, row: T): T {
  if (row.repository_id !== repositoryId) throw new Error('The CI response did not match this repository.');
  return row;
}

export function isPipelinePin(branch: string, pin: string): boolean {
  return nativeId.safeParse(branch).success && revision.safeParse(pin).success;
}

export async function fetchProjectRunners(id: string, signal?: AbortSignal) {
  const result = z.array(runner).max(32).parse(await requestJson(runners(id), { cache: 'no-store', signal }));
  return result.map((row) => assertRepository(id, row));
}

export async function registerProjectRunner(id: string, name: string, days: number, signal?: AbortSignal) {
  const parsed = registeredRunner.parse(await requestJson(runners(id), {
    method: 'POST', cache: 'no-store', signal, headers: mutationHeaders(),
    body: JSON.stringify({ name, expires_in_days: days }),
  }));
  return assertRepository(id, parsed);
}

export async function revokeProjectRunner(id: string, runnerId: string, signal?: AbortSignal) {
  await requestJson(`${runners(id)}/${encodeURIComponent(runnerId)}`, {
    method: 'DELETE', cache: 'no-store', signal, headers: mutationHeaders(),
  });
}

export async function fetchManualPipelines(id: string, signal?: AbortSignal) {
  const result = z.array(pipeline).max(30).parse(await requestJson(pipelines(id), { cache: 'no-store', signal }));
  return result.map((row) => assertRepository(id, row));
}

export async function queueManualPipeline(id: string, branchId: string, pin: string, signal?: AbortSignal, tags: readonly string[] = [], executor?: RunnerExecutor) {
  if (!isPipelinePin(branchId, pin)) throw new Error('Choose an exact Lore branch and revision.');
  const requiredTags = runnerTagsSchema.parse(tags);
  const parsed = pipeline.parse(await requestJson(pipelines(id), {
    method: 'POST', cache: 'no-store', signal, headers: mutationHeaders(),
    body: JSON.stringify({ branch_id: branchId, revision: pin, ...(requiredTags.length ? { tags: requiredTags } : {}), ...(executor ? { executor } : {}) }),
  }));
  if (parsed.branch_id !== branchId || parsed.revision !== pin || parsed.executor !== executor) throw new Error('The queued run did not match the selected revision and executor.');
  return assertRepository(id, parsed);
}

export async function cancelManualPipeline(id: string, runId: string, signal?: AbortSignal) {
  const result = pipeline.parse(await requestJson(`${pipelines(id)}/${encodeURIComponent(runId)}/cancel`, {
    method: 'POST', cache: 'no-store', signal, headers: mutationHeaders(),
  }));
  if (result.id !== runId || result.state !== 'cancelled' || !result.finished_at) {
    throw new Error('The CI response did not confirm cancellation of this pipeline.');
  }
  return assertRepository(id, result);
}
