import { z } from 'zod';
import { mutationHeaders } from './csrf';
import { requestErrorWithStatus, requestJson } from './request';

const result = z.object({
  state: z.enum(['unavailable', 'stale', 'clean', 'conflicting']),
  base_revision: z.string(),
  head_revision: z.string(),
  count: z.number().int().nonnegative(),
  paths: z.array(z.string()).max(30),
  detail: z.string(),
  can_resolve: z.boolean().optional(),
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

const revision = z.string().regex(/^[a-f0-9]{64}$/i);
const segment = z.discriminatedUnion('kind', [
  z.object({ kind: z.literal('clean'), text: z.string() }),
  z.object({ kind: z.literal('conflict'), source: z.string(), target: z.string() }),
]);
export type MergeSegment = z.infer<typeof segment>;
const preview = z.object({
  base_revision: revision,
  head_revision: revision,
  files: z.array(z.object({ path: z.string().min(1), source: z.string(), target: z.string(), segments: z.array(segment).min(1).optional() })).min(1).max(8),
});
export type ConflictPreview = z.infer<typeof preview>;

const resolverPath = (repo: string, id: string) =>
  `/api/v1/repos/${encodeURIComponent(repo)}/pulls/${encodeURIComponent(id)}/resolve-conflicts`;

export async function previewPullConflicts(repo: string, id: string, signal: AbortSignal): Promise<ConflictPreview> {
  return preview.parse(await requestJson(resolverPath(repo, id), {
    signal, cache: 'no-store', errorLabel: 'Conflict preview', createError: requestErrorWithStatus,
  }));
}

export async function savePullResolutions(repo: string, id: string, pins: ConflictPreview, contents: string[]) {
  const resolutions = pins.files.map(({ path }, i) => ({ path, content: contents[i] }));
  return z.object({ head_revision: revision }).parse(await requestJson(resolverPath(repo, id), {
    method: 'POST', headers: mutationHeaders(), cache: 'no-store', errorLabel: 'Conflict resolution',
    createError: requestErrorWithStatus,
    body: JSON.stringify({ base_revision: pins.base_revision, head_revision: pins.head_revision, resolutions }),
  }));
}
