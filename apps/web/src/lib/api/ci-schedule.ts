import { z } from 'zod';
import { mutationHeaders } from './csrf';
import { repositoryEndpoint } from './repository-endpoint';
import { requestErrorWithStatus, requestJson } from './request';

const route = (repository: string) => repositoryEndpoint(repository, 'ci-pipeline-schedule');
const schedule = z.object({
  branch_id: z.string().regex(/^[a-f0-9]{32}$/),
  interval_minutes: z.number().int().min(15).max(10080),
  parallel: z.boolean().optional(),
  cache: z.boolean().optional(),
  paused: z.boolean().optional(),
  instance_paused: z.boolean().default(false),
  next_at: z.number().int().positive(),
  last_at: z.number().int().nonnegative(),
  last_run_id: z.uuid().optional(),
  last_result: z.enum(['queued', 'already_queued', 'administrator_unavailable', 'branch_unavailable', 'approval_required', 'parallel_plan_incompatible', 'cache_required', 'cache_plan_incompatible', 'cache_variables', 'runner_unavailable', 'queue_full']).optional(),
}).refine((row) => !row.cache || row.parallel, 'Scheduled caches require parallel jobs.');
export type PipelineSchedule = z.infer<typeof schedule>;

export async function fetchPipelineSchedule(repo: string, signal: AbortSignal) {
  return schedule.nullable().parse(await requestJson(route(repo), { cache: 'no-store', signal, createError: requestErrorWithStatus }));
}

export async function savePipelineSchedule(repo: string, branch: string, interval: number, mode: { parallel: boolean; cache: boolean }, signal: AbortSignal) {
  const saved = schedule.parse(await requestJson(route(repo), {
    method: 'PUT', headers: mutationHeaders(), signal, createError: requestErrorWithStatus,
    body: JSON.stringify({ branch_id: branch, interval_minutes: interval, parallel: mode.parallel, cache: mode.cache }),
  }));
  if (saved.branch_id !== branch || saved.interval_minutes !== interval || Boolean(saved.parallel) !== mode.parallel || Boolean(saved.cache) !== mode.cache) {
    throw new Error('The saved schedule did not match your selection. Refresh the schedule before retrying.');
  }
  return saved;
}

export async function setPipelineSchedulePaused(repo: string, paused: boolean, signal: AbortSignal) {
  const saved = schedule.parse(await requestJson(route(repo), {
    method: 'PATCH', cache: 'no-store', headers: mutationHeaders(), signal, createError: requestErrorWithStatus,
    body: JSON.stringify({ paused }),
  }));
  if (saved.paused !== paused) {
    throw new Error('The saved pause state did not match your selection. Refresh the schedule before retrying.');
  }
  return saved;
}

export async function removePipelineSchedule(repo: string, signal: AbortSignal) {
  const result = await requestJson(route(repo), {
    method: 'DELETE', headers: mutationHeaders(), signal, createError: requestErrorWithStatus,
    fallbackMessage: 'Could not remove the pipeline schedule.',
  });
  if (result !== undefined) throw new Error('Could not remove the pipeline schedule.');
}
