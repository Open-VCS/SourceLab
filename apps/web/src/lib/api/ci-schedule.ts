import { z } from 'zod';
import { mutationHeaders } from './csrf';
import { repositoryEndpoint } from './repository-endpoint';
import { requestJson, requestResponse } from './request';

const route = (repository: string) => repositoryEndpoint(repository, 'ci-pipeline-schedule');
const schedule = z.object({
  branch_id: z.string().regex(/^[a-f0-9]{32}$/),
  interval_minutes: z.number().int().min(15).max(10080),
  parallel: z.boolean().optional(),
  next_at: z.number().int().positive(),
  last_at: z.number().int().nonnegative(),
  last_run_id: z.uuid().optional(),
  last_result: z.enum(['queued', 'already_queued', 'administrator_unavailable', 'branch_unavailable', 'approval_required', 'parallel_plan_incompatible', 'runner_unavailable', 'queue_full']).optional(),
});
export type PipelineSchedule = z.infer<typeof schedule>;

export async function fetchPipelineSchedule(repo: string, signal: AbortSignal) {
  return schedule.nullable().parse(await requestJson(route(repo), { cache: 'no-store', signal }));
}

export async function savePipelineSchedule(repo: string, branch: string, interval: number, parallel: boolean, signal: AbortSignal) {
  return schedule.parse(await requestJson(route(repo), {
    method: 'PUT', headers: mutationHeaders(), signal,
    body: JSON.stringify({ branch_id: branch, interval_minutes: interval, parallel }),
  }));
}

export async function removePipelineSchedule(repo: string, signal: AbortSignal) {
  const response = await requestResponse(route(repo), { method: 'DELETE', headers: mutationHeaders(), signal });
  if (response.status !== 204) throw new Error('Could not remove the pipeline schedule.');
}
