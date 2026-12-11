import { previewPluginIds } from './preview-plugins';
import { z } from 'zod';
import { requestJson } from './request';
import { mutationHeaders } from './csrf';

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

/** Opt into metadata at an exact pin; older servers and unsupported files return normal content. */
export const fetchFileOrAssetMetadata = async (
  repoId: string,
  path: string,
  revision: string,
): Promise<FileResponse | AssetMetadata> => {
  const params = new URLSearchParams({ path, revision, view: 'asset-metadata' });
  const payload = await requestJson(`/api/v1/repos/${encodeURIComponent(repoId)}/file?${params}`);
  const result = z.union([assetMetadataSchema, fileResponseSchema]).parse(payload);
  if ('view' in result && (result.path !== path || result.revision !== revision)) {
    throw new Error('File metadata did not match the requested revision and path.');
  }
  return result;
};

/** Raw content is intentionally returned as a same-origin URL for browser downloads/previews. */
export const rawFileUrl = (repoId: string, path: string, revision: string, download = false): string => {
  const params = new URLSearchParams({ path, revision });
  if (download) params.set('download', '1');
  return `/api/v1/repos/${encodeURIComponent(repoId)}/raw?${params.toString()}`;
};

/** A size- and type-checked preview at a full immutable Lore revision. */
export const imagePreviewUrl = (repoId: string, path: string, revision: string) =>
  `${rawFileUrl(repoId, path, revision)}&preview=image`;

export const rasterPreviewUrl = (repoId: string, path: string, revision: string) =>
  `${rawFileUrl(repoId, path, revision)}&preview=raster`;

/** A same-origin playback URL; the server verifies the pinned tree and media type. */
export const mediaPreviewUrl = (repoId: string, path: string, revision: string): string =>
  `/api/v1/repos/${encodeURIComponent(repoId)}/media-preview?${new URLSearchParams({ path, revision })}`;

/**
 * Fetch commit history for a repository.
 */
export const fetchHistory = async (
  repoId: string,
  limit?: number,
  revision?: string,
): Promise<HistoryResponse> => {
  const params = new URLSearchParams();
  if (limit) params.set('limit', limit.toString());
  if (revision) params.set('revision', revision);
  const query = params.toString() ? `?${params.toString()}` : '';
  const payload = await requestJson(`/api/v1/repos/${repoId}/history${query}`);
  return historyResponseSchema.parse(payload);
};

/**
 * Fetch README content from a repository.
 */
export async function fetchOptionalReadme(repoId: string, signal?: AbortSignal): Promise<ReadmeResponse | undefined> {
  const response = await fetch(`/api/v1/repos/${encodeURIComponent(repoId)}/readme`, {
    credentials: 'same-origin', cache: 'no-store', signal,
  });
  if (response.status === 404) return undefined;
  if (!response.ok) throw new Error('Could not load the team README.');
  return readmeResponseSchema.parse(await response.json());
}

export const fetchReadme = async (repoId: string, revision?: string): Promise<ReadmeResponse> => {
  const query = revision ? `?${new URLSearchParams({revision})}` : '';
  const payload = await requestJson(`/api/v1/repos/${repoId}/readme${query}`);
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
  reviewHunks = false,
): Promise<CompareResponse> => {
  const params = new URLSearchParams({ base });
  if (head) params.set('head', head);
  if (reviewHunks) params.set('review_hunks', 'true');
  const payload = await requestJson(`/api/v1/repos/${repoId}/compare?${params.toString()}`);
  return compareResponseSchema.parse(payload);
};

// OIDC device approval (RFC 8628 browser step)

export const deviceScopeSchema = z.enum(['lore:read', 'lore:write']);
export type DeviceScope = z.infer<typeof deviceScopeSchema>;

export const deviceAuthorizationStatusSchema = z.enum([
  'pending',
  'approved',
  'denied',
  'consumed',
  'expired',
]);
export type DeviceAuthorizationStatus = z.infer<typeof deviceAuthorizationStatusSchema>;

export const deviceAuthorizationSchema = z.object({
  user_code: z.string().min(1),
  client_id: z.string().min(1),
  scopes: z.array(deviceScopeSchema),
  status: deviceAuthorizationStatusSchema,
  expires_at: z.string().min(1),
  approval_blocked_reason: z.string().min(1).optional(),
});

export const deviceDecisionSchema = z.object({
  user_code: z.string().min(1),
  status: z.enum(['approved', 'denied']),
});

export type DeviceAuthorization = z.infer<typeof deviceAuthorizationSchema>;
export type DeviceDecision = z.infer<typeof deviceDecisionSchema>;

/** GET /api/v1/auth/device?user_code=... for the signed-in browser user. */
export const fetchDeviceAuthorization = async (
  userCode: string,
): Promise<DeviceAuthorization> => {
  const params = new URLSearchParams({ user_code: userCode });
  const payload = await requestJson(`/api/v1/auth/device?${params.toString()}`, {
    errorLabel: 'Device approval API',
  });
  return deviceAuthorizationSchema.parse(payload);
};

/** POST /api/v1/auth/device/approve */
export const approveDevice = async (userCode: string): Promise<DeviceDecision> => {
  const payload = await requestJson('/api/v1/auth/device/approve', {
    method: 'POST',
    headers: mutationHeaders(),
    body: JSON.stringify({ user_code: userCode }),
    errorLabel: 'Device approval API',
  });
  return deviceDecisionSchema.parse(payload);
};

/** POST /api/v1/auth/device/deny */
export const denyDevice = async (userCode: string): Promise<DeviceDecision> => {
  const payload = await requestJson('/api/v1/auth/device/deny', {
    method: 'POST',
    headers: mutationHeaders(),
    body: JSON.stringify({ user_code: userCode }),
    errorLabel: 'Device approval API',
  });
  return deviceDecisionSchema.parse(payload);
};

const repositoryBranchSchema = z.object({
  id: z.string().min(1),
  name: z.string().min(1),
  category: z.string(),
  revision: z.string().regex(/^[a-f\d]{64}$/i),
  current: z.boolean(),
  created_at: z.string().optional(),
});
export type RepositoryBranch = z.infer<typeof repositoryBranchSchema>;

export async function fetchRepositoryBranches(repoId: string) {
  return z.object({ branches: z.array(repositoryBranchSchema) }).parse(
    await requestJson(`/api/v1/repos/${encodeURIComponent(repoId)}/branches`, { cache: 'no-store' }),
  );
}

export async function fetchBranchCatalog(repoId: string, include = '') {
  const params = include ? `?${new URLSearchParams({ include })}` : '';
  return z.object({
    branches: z.array(repositoryBranchSchema),
    default_id: z.string(),
    can_publish: z.boolean(),
  }).parse(await requestJson(`/api/v1/repos/${encodeURIComponent(repoId)}/branch-catalog${params}`, { cache: 'no-store' }));
}

const branchTipSchema = z.object({ revision: z.string(), summary: z.string(), committed_at: z.string() });
export type BranchTip = z.infer<typeof branchTipSchema>;

export async function fetchBranchTip(repoId: string, branch: RepositoryBranch, signal: AbortSignal) {
  return branchTipSchema.parse(await requestJson(
    `/api/v1/repos/${encodeURIComponent(repoId)}/branches/${encodeURIComponent(branch.id)}/tip?revision=${encodeURIComponent(branch.revision)}`,
    { cache: 'no-store', signal },
  ));
}

export async function publishRepositoryBranch(repoId: string, name: string, from: RepositoryBranch) {
  return repositoryBranchSchema.parse(await requestJson(`/api/v1/repos/${encodeURIComponent(repoId)}/branches`, {
    method: 'POST',
    headers: mutationHeaders(),
    body: JSON.stringify({ name, from: from.id, revision: from.revision }),
  }));
}

export async function findRepositoryFiles(repoId: string, q: string, revision?: string) {
  const params = new URLSearchParams({ q });
  if (revision) params.set('revision', revision);
  return z.object({ items: z.array(treeEntrySchema), truncated: z.boolean() }).parse(
    await requestJson(`/api/v1/repos/${encodeURIComponent(repoId)}/find-files?${params}`, { cache: 'no-store' }),
  );
}

export async function fetchRepositoryStar(repoId: string) {
  return z.object({ starred: z.boolean(), count: z.int().nonnegative() }).parse(
    await requestJson(`/api/v1/repos/${encodeURIComponent(repoId)}/star`, { cache: 'no-store' }),
  );
}

const repositoryPull = z.object({
  id: z.string().min(1),
  title: z.string().min(1),
  state: z.string(),
  draft: z.boolean().optional(),
  source_branch: z.string(),
  target_branch: z.string(),
  updated_at: z.string(),
  href: z.string().startsWith('/dashboard/pulls/'),
});
export type RepositoryPull = z.infer<typeof repositoryPull>;

export async function fetchRepositoryPulls(repoId: string, offset = 0) {
  return z.object({ items: z.array(repositoryPull), next_offset: z.int().nonnegative().nullable() }).parse(
    await requestJson(`/api/v1/repos/${encodeURIComponent(repoId)}/pulls?offset=${offset}`, { cache: 'no-store' }),
  );
}
