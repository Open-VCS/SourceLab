import { addCodeBranch } from '../repositories/public-code';
import { z } from 'zod';
import { requestJson } from './request';

const revisionHash = z.string().regex(/^[0-9a-f]{64}$/);
const entrySchema = z.object({
  path: z.string().min(1),
  revision: revisionHash,
  summary: z.string().min(1),
  committed_at: z.iso.datetime().optional(),
});
const lastChangesSchema = z.object({
  revision: revisionHash,
  changes: z.array(entrySchema).max(4096),
  complete: z.boolean(),
  cursor: z.uuid().optional(),
});

export type LastChange = z.infer<typeof entrySchema>;

export async function fetchLastChanges(inputs: {
  repoId: string;
  revision: string;
  path: string;
  signal: AbortSignal;
  cursor?: string;
  offset?: number;
  codeBranch?: string;
}) {
  const { repoId, revision, path, signal, cursor, offset = 0, codeBranch } = inputs;
  const query = new URLSearchParams({ revision });
  addCodeBranch(query, codeBranch);
  if (path) query.set('path', path);
  if (cursor) {
    query.set('cursor', cursor);
    query.set('offset', String(offset));
  }
  const result = lastChangesSchema.parse(await requestJson(
    `/api/v1/repos/${encodeURIComponent(repoId)}/last-changes?${query}`, { cache: 'no-store', signal },
  ));
  if (result.revision !== revision) throw new Error('Last-change revision did not match.');
  return result;
}
