import { publicPullEndpoint } from './public-pull-endpoint';
import { addCodeBranch } from '../repositories/public-code';
import { previewPluginIds } from './preview-plugins';
import { z } from 'zod';
import { repositoryEndpoint, withQuery } from './repository-endpoint';
import { requestErrorWithStatus, requestJson, requestOptionalJson } from './request';

// Tree entry schema
export const treeEntrySchema = z.object({
  path: z.string(),
  kind: z.enum(['file', 'dir']),
});

export const treeResponseSchema = z.object({
  entries: z.array(treeEntrySchema),
  revision: z.string(),
  verified_revision: z.string().regex(/^[0-9a-f]{64}$/).optional(),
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

const assetMetadataSchema = z.object({
  view: z.literal('asset-metadata'),
  path: z.string(),
  revision: z.string().regex(/^[a-f0-9]{64}$/),
  size: z.number().int().nonnegative(),
  preview_plugin: z.enum(previewPluginIds),
});
export type AssetMetadata = z.infer<typeof assetMetadataSchema>;


// History entry schema
export const historyEntrySchema = z.object({
  revision: z.string(),
  summary: z.string(),
  author: z.string().optional(),
  committed_at: z.string().optional(),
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
  previous_path: z.string().optional(),
  path: z.string(),
  action: z.enum(['add', 'delete', 'keep', 'move']),
  patch: z.string(),
  patch_omitted: z.enum(['file_bytes', 'diff_lines']).optional(),
  binary: z.boolean(),
  additions: z.number().int().nonnegative(),
  deletions: z.number().int().nonnegative(),
  review_hunks: z.array(z.object({
    base_start: z.number().int().nonnegative(),
    head_start: z.number().int().nonnegative(),
    base_count: z.number().int().nonnegative(),
    head_count: z.number().int().nonnegative(),
  })).optional(),
});

export const compareResponseSchema = z.object({
  repository_id: z.uuid().optional(),
  base: z.string(),
  head: z.string(),
  files: z.array(compareFileSchema),
  files_changed: z.number().int().nonnegative(),
  files_omitted: z.number().int().nonnegative().optional(),
  additions: z.number().int().nonnegative(),
  deletions: z.number().int().nonnegative(),
});

export type CompareFile = z.infer<typeof compareFileSchema>;
export type CompareResponse = z.infer<typeof compareResponseSchema>;

// README schema
export const readmeResponseSchema = z.object({
  content: z.string(),
  path: z.string(),
  revision: z.string().optional(),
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
  options: { webOverview?: boolean; codeBranch?: string } = {},
): Promise<TreeResponse> => {
  const params = new URLSearchParams();
  if (path) params.set('path', path);
  if (revision) params.set('revision', revision);
  addCodeBranch(params, options.codeBranch);
  const payload = await requestJson(withQuery(repositoryEndpoint(repoId, 'tree'), params), {
    headers: options.webOverview ? { 'X-SourceLab-Web-Overview': '1' } : undefined,
    createError: requestErrorWithStatus,
  });
  return treeResponseSchema.parse(payload);
};

/**
 * Fetch file content from a repository.
 */
export const fetchFile = async (
  repoId: string,
  path: string,
  revision?: string,
  signal?: AbortSignal,
  codeBranch?: string,
): Promise<FileResponse> => {
  const params = new URLSearchParams({ path });
  if (revision) params.set('revision', revision);
  addCodeBranch(params, codeBranch);
  const payload = await requestJson(withQuery(repositoryEndpoint(repoId, 'file'), params), {
    signal, createError: requestErrorWithStatus,
  });
  return fileResponseSchema.parse(payload);
};

/** Opt into metadata at an exact pin; older servers and unsupported files return normal content. */
export const fetchFileOrAssetMetadata = async (
  repoId: string,
  path: string,
  revision: string,
  codeBranch?: string,
): Promise<FileResponse | AssetMetadata> => {
  const params = new URLSearchParams({ path, revision, view: 'asset-metadata' });
  addCodeBranch(params, codeBranch);
  const payload = await requestJson(withQuery(repositoryEndpoint(repoId, 'file'), params), {
    createError: requestErrorWithStatus,
  });
  const result = z.union([assetMetadataSchema, fileResponseSchema]).parse(payload);
  if ('view' in result && (result.path !== path || result.revision !== revision)) {
    throw new Error('File metadata did not match the requested revision and path.');
  }
  return result;
};

/** Raw content is intentionally returned as a same-origin URL for browser downloads/previews. */
export const rawFileUrl = (
  repoId: string, path: string, revision: string, download = false, codeBranch?: string,
): string => {
  const params = new URLSearchParams({ path, revision });
  if (download) params.set('download', '1');
  addCodeBranch(params, codeBranch);
  return withQuery(repositoryEndpoint(repoId, 'raw'), params);
};

/** A size- and type-checked preview at a full immutable Lore revision. */
export const imagePreviewUrl = (repoId: string, path: string, revision: string, codeBranch?: string) =>
  `${rawFileUrl(repoId, path, revision, false, codeBranch)}&preview=image`;

export const rasterPreviewUrl = (repoId: string, path: string, revision: string) =>
  `${rawFileUrl(repoId, path, revision)}&preview=raster`;

/** A same-origin playback URL; the server verifies the pinned tree and media type. */
export const mediaPreviewUrl = (repoId: string, path: string, revision: string): string =>
  withQuery(repositoryEndpoint(repoId, 'media-preview'), new URLSearchParams({ path, revision }));

/**
 * Fetch commit history for a repository.
 */
export const fetchHistory = async (
  repoId: string,
  limit?: number,
  revision?: string,
  codeBranch?: string,
): Promise<HistoryResponse> => {
  const params = new URLSearchParams();
  if (limit) params.set('limit', limit.toString());
  if (revision) params.set('revision', revision);
  addCodeBranch(params, codeBranch);
  const payload = await requestJson(withQuery(repositoryEndpoint(repoId, 'history'), params), {
    createError: requestErrorWithStatus,
  });
  return historyResponseSchema.parse(payload);
};

/**
 * Fetch README content from a repository.
 */
export async function fetchOptionalReadme(repoId: string, signal?: AbortSignal): Promise<ReadmeResponse | undefined> {
  const payload = await requestOptionalJson(
    repositoryEndpoint(repoId, 'readme'),
    'Could not load the team README.',
    signal,
  );
  return payload === undefined ? undefined : readmeResponseSchema.parse(payload);
}

export const fetchReadme = async (
  repoId: string,
  revision?: string,
  options: { path?: string; signal?: AbortSignal; codeBranch?: string } = {},
): Promise<ReadmeResponse> => {
  const params = new URLSearchParams();
  if (revision) params.set('revision', revision);
  if (options.path) params.set('path', options.path);
  addCodeBranch(params, options.codeBranch);
  const payload = await requestJson(withQuery(repositoryEndpoint(repoId, 'readme'), params), {
    signal: options.signal, createError: requestErrorWithStatus,
  });
  return readmeResponseSchema.parse(payload);
};

/**
 * Commit files to a repository.
 */
export const commitFiles = async (
  repoId: string,
  request: CommitRequest,
): Promise<CommitResponse> => {
  const payload = await requestJson(repositoryEndpoint(repoId, 'commit'), {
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
  reviewHunks = false,
): Promise<CompareResponse> => {
  const params = new URLSearchParams({ base });
  if (head) params.set('head', head);
  if (reviewHunks) params.set('review_hunks', 'true');
  const payload = await requestJson(withQuery(repositoryEndpoint(repoId, 'compare'), params));
  return compareResponseSchema.parse(payload);
};

export async function fetchPublicPullCompare(repoId: string, pullId: string): Promise<CompareResponse> {
  return compareResponseSchema.parse(await requestJson(`${publicPullEndpoint(repoId, pullId)}/compare`, { cache: 'no-store' }));
}

export async function findRepositoryFiles(repoId: string, q: string, revision?: string, codeBranch?: string) {
  const params = new URLSearchParams({ q });
  if (revision) params.set('revision', revision);
  addCodeBranch(params, codeBranch);
  return z.object({ items: z.array(treeEntrySchema), truncated: z.boolean() }).parse(
    await requestJson(withQuery(repositoryEndpoint(repoId, 'find-files'), params), { cache: 'no-store' }),
  );
}

export async function fetchRepositoryStar(repoId: string) {
  return z.object({ starred: z.boolean(), count: z.int().nonnegative() }).parse(
    await requestJson(repositoryEndpoint(repoId, 'star'), { cache: 'no-store' }),
  );
}

// Compatibility re-exports keep the established `$lib/api/lore` entry point
// working for consumers while these concerns live in focused modules.
export * from './branches';
export * from './device-auth';
export * from './pull-summary';
