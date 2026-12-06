import { z } from 'zod';
import { requestJson } from './request';

// Tree entry schema
export const treeEntrySchema = z.object({
  path: z.string(),
  kind: z.enum(['file', 'dir']),
});

export const treeResponseSchema = z.object({
  entries: z.array(treeEntrySchema),
  revision: z.string(),
});

export type TreeEntry = z.infer<typeof treeEntrySchema>;
export type TreeResponse = z.infer<typeof treeResponseSchema>;

// File content schema
export const fileResponseSchema = z.object({
  content: z.string(),
  is_binary: z.boolean(),
  path: z.string(),
  revision: z.string(),
  size: z.number().int().nonnegative().optional(),
  truncated: z.boolean().optional(),
  mime: z.string().optional(),
});

export type FileResponse = z.infer<typeof fileResponseSchema>;

// History entry schema
export const historyEntrySchema = z.object({
  revision: z.string(),
  summary: z.string(),
});

export const historyResponseSchema = z.object({
  entries: z.array(historyEntrySchema),
  has_more: z.boolean(),
  total: z.number().int().nonnegative(),
});

export type HistoryEntry = z.infer<typeof historyEntrySchema>;
export type HistoryResponse = z.infer<typeof historyResponseSchema>;

// Revision comparison schemas
export const compareFileSchema = z.object({
  path: z.string(),
  action: z.enum(['add', 'delete', 'keep', 'move']),
  patch: z.string(),
  binary: z.boolean(),
  additions: z.number().int().nonnegative(),
  deletions: z.number().int().nonnegative(),
});

export const compareResponseSchema = z.object({
  base: z.string(),
  head: z.string(),
  files: z.array(compareFileSchema),
  files_changed: z.number().int().nonnegative(),
  additions: z.number().int().nonnegative(),
  deletions: z.number().int().nonnegative(),
});

export type CompareFile = z.infer<typeof compareFileSchema>;
export type CompareResponse = z.infer<typeof compareResponseSchema>;

// README schema
export const readmeResponseSchema = z.object({
  content: z.string(),
  path: z.string(),
});

export type ReadmeResponse = z.infer<typeof readmeResponseSchema>;

// Commit request/response
export const commitRequestSchema = z.object({
  message: z.string().min(1),
  files: z.array(z.string()),
});

export const commitResponseSchema = z.object({
  revision: z.string(),
  message: z.string(),
});

export type CommitRequest = z.infer<typeof commitRequestSchema>;
export type CommitResponse = z.infer<typeof commitResponseSchema>;

/**
 * Fetch the tree listing for a repository.
 */
export const fetchTree = async (
  repoId: string,
  path?: string,
  revision?: string,
): Promise<TreeResponse> => {
  const params = new URLSearchParams();
  if (path) params.set('path', path);
  if (revision) params.set('revision', revision);
  const query = params.toString() ? `?${params.toString()}` : '';
  const payload = await requestJson(`/api/v1/repos/${repoId}/tree${query}`);
  return treeResponseSchema.parse(payload);
};

/**
 * Fetch file content from a repository.
 */
export const fetchFile = async (
  repoId: string,
  path: string,
  revision?: string,
): Promise<FileResponse> => {
  const params = new URLSearchParams({ path });
  if (revision) params.set('revision', revision);
  const payload = await requestJson(`/api/v1/repos/${repoId}/file?${params.toString()}`);
  return fileResponseSchema.parse(payload);
};

/** Raw content is intentionally returned as a same-origin URL for browser downloads/previews. */
export const rawFileUrl = (repoId: string, path: string, revision: string, download = false): string => {
  const params = new URLSearchParams({ path, revision });
  if (download) params.set('download', '1');
  return `/api/v1/repos/${encodeURIComponent(repoId)}/raw?${params.toString()}`;
};

/**
 * Fetch commit history for a repository.
 */
export const fetchHistory = async (
  repoId: string,
  limit?: number,
): Promise<HistoryResponse> => {
  const params = new URLSearchParams();
  if (limit) params.set('limit', limit.toString());
  const query = params.toString() ? `?${params.toString()}` : '';
  const payload = await requestJson(`/api/v1/repos/${repoId}/history${query}`);
  return historyResponseSchema.parse(payload);
};

/**
 * Fetch README content from a repository.
 */
export const fetchReadme = async (repoId: string): Promise<ReadmeResponse> => {
  const payload = await requestJson(`/api/v1/repos/${repoId}/readme`);
  return readmeResponseSchema.parse(payload);
};

/**
 * Commit files to a repository.
 */
export const commitFiles = async (
  repoId: string,
  request: CommitRequest,
): Promise<CommitResponse> => {
  const payload = await requestJson(`/api/v1/repos/${repoId}/commit`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(request),
  });
  return commitResponseSchema.parse(payload);
};

/**
 * Compare two revisions and return the per-file unified patches.
 */
export const fetchCompare = async (
  repoId: string,
  base: string,
  head?: string,
): Promise<CompareResponse> => {
  const params = new URLSearchParams({ base });
  if (head) params.set('head', head);
  const payload = await requestJson(`/api/v1/repos/${repoId}/compare?${params.toString()}`);
  return compareResponseSchema.parse(payload);
};
