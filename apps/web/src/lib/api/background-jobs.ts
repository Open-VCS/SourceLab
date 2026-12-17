import { z } from 'zod';
import { readJsonWithDeadline } from './read-deadline';
import { requestErrorWithStatus } from './request';

export type BackgroundQueue = 'ci' | 'pipeline_schedules' | 'revision_checks' | 'merges' | 'mirrors' | 'webhooks' | 'issue_email';

const snapshotSchema = z.object({
  jobs: z.array(z.object({
    id: z.string().min(1),
    repository_id: z.string(),
    repository: z.string(),
    runner_id: z.string(),
    state: z.string().min(1),
    time_unix: z.int().nonnegative(),
    last_decision_unix: z.int().positive().optional(),
    next_attempt_unix: z.int().nonnegative().optional(),
    schedule_paused: z.boolean().optional(),
    mirror_pause_scope: z.enum(['team', 'repository']).optional(),
  })).max(25),
  sampled_at: z.iso.datetime(),
  has_more: z.boolean(),
  instance_read_only: z.boolean().optional(),
  scheduling_paused: z.boolean().optional(),
  email_summary: z.object({
    counts: z.record(z.string(), z.int().nonnegative()),
    oldest_pending_unix: z.int().nonnegative(),
    paused_reason: z.string().optional(),
  }).optional(),
  next_after: z.string().min(1).max(256).nullish(),
});

export type BackgroundJobs = z.infer<typeof snapshotSchema>;

export async function fetchBackgroundJobs(queue: BackgroundQueue, search = '', state = '', after = '', signal?: AbortSignal): Promise<BackgroundJobs> {
  const query = new URLSearchParams({ queue });
  if (search) query.set('q', search);
  if (state) query.set('state', state);
  if (after) query.set('after', after);
  return snapshotSchema.parse(await readJsonWithDeadline(`/api/v1/admin/background-jobs?${query}`, {
    errorLabel: 'Background jobs API',
    createError: requestErrorWithStatus,
    signal,
  }, 'SourceLab did not respond to the background jobs request.'));
}
