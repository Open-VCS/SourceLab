import { z } from 'zod';
import { requestJson } from './request';

const result = z.object({
  state: z.enum(['unavailable', 'stale', 'clean', 'conflicting']),
  base_revision: z.string(),
  head_revision: z.string(),
  count: z.number().int().nonnegative(),
  paths: z.array(z.string()).max(30),
  detail: z.string(),
  ancestor_revision: z.string().regex(/^[a-f0-9]{64}$/i).optional(),
  graph_paths: z.array(z.string()).max(30).optional(),
});
export type PullConflictReport = z.infer<typeof result>;

export async function fetchPullConflictReport(repo: string, id: string, signal: AbortSignal) {
  return result.parse(await requestJson(
    `/api/v1/repos/${encodeURIComponent(repo)}/pulls/${encodeURIComponent(id)}/conflicts`,
    { cache: 'no-store', signal },
  ));
}
