import { z } from 'zod';
import { compareResponseSchema, historyEntrySchema } from './lore';
import { requestJson } from './request';

const hash = z.string().regex(/^[a-f0-9]{64}$/);
const schema = historyEntrySchema.extend({
  revision: hash,
  parents: z.array(hash).max(2),
  selected_parent: z.union([z.literal(0), z.literal(1), z.literal(2)]),
  comparison: compareResponseSchema.optional(),
  initial_files: z.array(z.string()).optional(),
  excluded_links: z.number().int().nonnegative().optional(),
  change_error: z.string().optional(),
});

export type CommitChanges = z.infer<typeof schema>;

export async function fetchCommitChanges(
  repo: string, revision: string, parent: string, signal: AbortSignal, branch?: string,
): Promise<CommitChanges> {
  const params = new URLSearchParams({ revision });
  if (parent) params.set('parent', parent);
  if (branch) params.set('branch', branch);
  const response = schema.parse(await requestJson(
    `/api/v1/repos/${encodeURIComponent(repo)}/commit-details?${params}`, { signal, cache: 'no-store' },
  ));
  if (response.revision !== revision || (response.comparison && (
    response.comparison.repository_id !== repo || response.comparison.head !== revision ||
    response.comparison.base !== response.parents[response.selected_parent - 1]
  ))) throw new Error('Lore returned a different commit than requested.');
  return response;
}
