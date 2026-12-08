import { z } from 'zod';
import { mutationHeaders } from './csrf';
import { requestJson } from './request';

const releaseSchema = z.object({
  id: z.uuid(),
  version: z.string(),
  title: z.string(),
  notes: z.string(),
  branch_id: z.string().regex(/^[a-f\d]{32}$/),
  branch_name: z.string(),
  revision: z.string().regex(/^[a-f\d]{64}$/),
  created_at: z.string(),
  updated_at: z.string(),
  download_url: z.string().optional(),
});

const releaseListSchema = z.object({
  releases: z.array(releaseSchema),
  total: z.int().nonnegative(),
  can_publish: z.boolean(),
  can_edit: z.boolean(),
});

export type RepositoryRelease = z.infer<typeof releaseSchema>;
export type RepositoryReleaseList = z.infer<typeof releaseListSchema>;
type ReleaseMetadata = { title: string; notes: string };
type ReleaseInput = ReleaseMetadata & { version: string; branch_id: string; revision: string };

const route = (repoId: string) => `/api/v1/repos/${encodeURIComponent(repoId)}/releases`;

export async function fetchRepositoryReleases(
  repoId: string,
  options: { limit?: number; offset?: number; id?: string; signal?: AbortSignal } = {},
): Promise<RepositoryReleaseList> {
  const { signal } = options;
  const params = new URLSearchParams();
  if (options.limit !== undefined) params.set('limit', String(options.limit));
  if (options.offset !== undefined) params.set('offset', String(options.offset));
  if (options.id) params.set('id', options.id);
  return releaseListSchema.parse(await requestJson(`${route(repoId)}?${params}`, { cache: 'no-store', signal }));
}

export async function publishRepositoryRelease(repoId: string, input: ReleaseInput): Promise<RepositoryRelease> {
  return releaseSchema.parse(await requestJson(route(repoId), {
    method: 'POST', headers: mutationHeaders(), body: JSON.stringify(input),
  }));
}

export async function editRepositoryRelease(repoId: string, releaseId: string, input: ReleaseMetadata): Promise<RepositoryRelease> {
  return releaseSchema.parse(await requestJson(`${route(repoId)}/${encodeURIComponent(releaseId)}`, {
    method: 'PATCH', headers: mutationHeaders(), body: JSON.stringify(input),
  }));
}
