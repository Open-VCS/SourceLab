import { z } from 'zod';
import { readWithDeadline } from './read-deadline';
import { requestJson } from './request';

export type BackgroundQueue = 'ci' | 'revision_checks' | 'merges' | 'mirrors' | 'webhooks';

const snapshotSchema = z.object({
  jobs: z.array(z.object({
    id: z.string().min(1),
    repository_id: z.string(),
    repository: z.string(),
    runner_id: z.string(),
    state: z.string().min(1),
    time_unix: z.int().nonnegative(),
  })).max(25),
  sampled_at: z.iso.datetime(),
  has_more: z.boolean(),
});

export type BackgroundJobs = z.infer<typeof snapshotSchema>;

export function fetchBackgroundJobs(queue: BackgroundQueue, search = '', state = ''): Promise<BackgroundJobs> {
  const query = new URLSearchParams({ queue });
  if (search) query.set('q', search);
  if (state) query.set('state', state);
  return readWithDeadline(
    async (signal) => snapshotSchema.parse(await requestJson(`/api/v1/admin/background-jobs?${query}`, {
      cache: 'no-store',
      errorLabel: 'Background jobs API',
      signal,
    })),
    'SourceLab did not respond to the background jobs request.',
  );
}
