import { z } from 'zod';
import { mutationHeaders } from './csrf';
import { requestJson } from './request';

const packageSchema = z.object({
  id: z.uuid(), name: z.string(), version: z.string(), filename: z.string(),
  sha256: z.string().regex(/^[a-f\d]{64}$/), size_bytes: z.int().positive(),
  created_at: z.string(), download_url: z.string().startsWith('/api/v1/repos/'),
});
const packageListSchema = z.object({
  packages: z.array(packageSchema), total: z.int().nonnegative(),
  can_publish: z.boolean(), max_file_bytes: z.int().positive(),
});
export type RepositoryPackage = z.infer<typeof packageSchema>;
export type RepositoryPackageList = z.infer<typeof packageListSchema>;

const route = (id: string) => `/api/v1/repos/${encodeURIComponent(id)}/packages`;

export async function fetchRepositoryPackages(
  repoId: string,
  { limit, offset, id, signal }: { limit?: number; offset?: number; id?: string; signal?: AbortSignal } = {},
): Promise<RepositoryPackageList> {
  const params = new URLSearchParams();
  if (limit !== undefined) params.set('limit', String(limit));
  if (offset !== undefined) params.set('offset', String(offset));
  if (id) params.set('id', id);
  return packageListSchema.parse(await requestJson(`${route(repoId)}?${params}`, { cache: 'no-store', signal }));
}

export async function publishRepositoryPackage(repoId: string, name: string, version: string, file: File): Promise<RepositoryPackage> {
  const data = new FormData();
  data.set('name', name);
  data.set('version', version);
  data.set('file', file);
  const response = await fetch(route(repoId), {
    method: 'POST', body: data, headers: mutationHeaders(), credentials: 'same-origin',
  });
  const payload: unknown = await response.json().catch(() => null);
  if (!response.ok) {
    const error = z.object({ error: z.string() }).safeParse(payload);
    throw new Error(error.success ? error.data.error : `Package upload failed (${response.status}).`);
  }
  return packageSchema.parse(payload);
}

export async function removeRepositoryPackage(repoId: string, id: string): Promise<void> {
  await requestJson(`${route(repoId)}/${encodeURIComponent(id)}`, { method: 'DELETE', headers: mutationHeaders() });
}

export async function fetchRepositoryPackageFile(entry: RepositoryPackage): Promise<Blob> {
  const response = z.instanceof(Response).parse(await requestJson(entry.download_url, { cache: 'no-store', rawResponse: true }));
  if (!response.ok) {
    const error = z.object({ error: z.string() }).safeParse(await response.json().catch(() => null));
    throw new Error(error.success ? error.data.error : `Package download failed (${response.status}).`);
  }
  if (response.headers.get('Content-Type') !== 'application/octet-stream' ||
      !response.headers.get('Content-Disposition')?.startsWith('attachment')) {
    throw new Error('SourceLab did not return a package attachment.');
  }
  return response.blob();
}
