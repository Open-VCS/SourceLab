import { z } from 'zod';

import { mutationHeaders } from './csrf';
import { repositoryIconVersionSchema } from './repository-icon';
import { requestJson } from './request';

export const repositoryPermissionsSchema = z.object({
  can_view: z.boolean(),
  can_write: z.boolean(),
  can_admin: z.boolean(),
  can_create_issue: z.boolean(),
  can_comment_on_issue: z.boolean().optional(),
  issue_creation_restriction: z.string().optional(),
  archived: z.boolean(),
  issues_enabled: z.boolean(),
  pulls_enabled: z.boolean(),
});

export const repositorySettingsDetailSchema = z.object({
  id: z.uuid(),
  project_id: z.uuid(),
  slug: z.string().min(1),
  description: z.string(),
  website: z.string().optional(),
  topics: z.array(z.string()).optional(),
  icon_version: repositoryIconVersionSchema.optional(),
  visibility: z.enum(['public', 'private']),
  archived: z.boolean(),
  issues_enabled: z.boolean(),
  pulls_enabled: z.boolean(),
  provisioning_state: z.string().min(1),
  lore_remote_name: z.string().min(1),
  lore_remote_url: z.string().nullable(),
  created_at: z.string(),
});

export const userSummarySchema = z.object({
  id: z.uuid(),
  username: z.string().min(1),
});

export const collaboratorSchema = z.object({
  id: z.uuid(),
  repository_id: z.uuid(),
  user_id: z.uuid(),
  username: z.string(),
  role: z.enum(['read', 'write', 'admin']),
  created_at: z.string(),
});

export const repositoryStorageSchema = z.object({
  storage_bytes: z.number().int().nonnegative(),
  revision_count: z.number().int().nonnegative(),
  latest_revision: z.string(),
  stats_available: z.boolean(),
});

export const repositorySettingsSchema = z.object({
  repository: repositorySettingsDetailSchema,
  owner: userSummarySchema,
  collaborators: z.array(collaboratorSchema),
  storage: repositoryStorageSchema,
  default_branch_supported: z.boolean(),
  team_requires_private: z.boolean().optional(),
  managed_deletion_pause_scope: z.enum(['team', 'instance']).optional(),
  managed_deletion_allowed: z.boolean().optional(),
  issue_intake: z.object({
    repository_paused: z.boolean(),
    inherited_restriction: z.string().optional(),
    effective_restriction: z.string().optional(),
  }).optional(),
});

export type RepositoryPermissions = z.infer<typeof repositoryPermissionsSchema>;
export type RepositorySettingsDetail = z.infer<
  typeof repositorySettingsDetailSchema
>;
export type RepositorySettings = z.infer<typeof repositorySettingsSchema>;
export type Collaborator = z.infer<typeof collaboratorSchema>;
export type RepositoryStorage = z.infer<typeof repositoryStorageSchema>;
export type UserSummary = z.infer<typeof userSummarySchema>;
export type CollaboratorRole = Collaborator['role'];

export type RepositorySettingsUpdate = {
  slug?: string;
  description?: string;
  website?: string;
  topics?: string[];
  visibility?: 'public' | 'private';
  issues_enabled?: boolean;
  pause_new_issues?: boolean;
  pulls_enabled?: boolean;
};

const settingsPath = (repositoryId: string): string =>
  `/api/v1/repos/${encodeURIComponent(repositoryId)}/settings`;

export const fetchRepositoryPermissions = async (
  repositoryId: string,
): Promise<RepositoryPermissions> => {
  const payload = await requestJson(
    `/api/v1/repos/${encodeURIComponent(repositoryId)}/permissions`,
  );
  return repositoryPermissionsSchema.parse(payload);
};

export const fetchRepositorySettings = async (
  repositoryId: string,
): Promise<RepositorySettings> => {
  const payload = await requestJson(`${settingsPath(repositoryId)}?include_storage=false`);
  return repositorySettingsSchema.parse(payload);
};

export const updateRepositorySettings = async (
  repositoryId: string,
  updates: RepositorySettingsUpdate,
): Promise<RepositorySettings> => {
  await requestJson(`/api/v1/repos/${encodeURIComponent(repositoryId)}`, {
    method: 'PATCH',
    body: JSON.stringify(updates),
    headers: mutationHeaders(),
  });
  return fetchRepositorySettings(repositoryId);
};

export const searchUsers = async (query: string): Promise<UserSummary[]> => {
  const payload = await requestJson(
    `/api/v1/users/search?query=${encodeURIComponent(query)}`,
  );
  return z.array(userSummarySchema).parse(payload);
};

export const addCollaborator = async (
  repositoryId: string,
  userId: string,
  role: CollaboratorRole,
): Promise<Collaborator> => {
  const payload = await requestJson(
    `/api/v1/repos/${encodeURIComponent(repositoryId)}/collaborators`,
    {
      method: 'POST',
      body: JSON.stringify({ user_id: userId, role }),
      headers: mutationHeaders(),
    },
  );
  return collaboratorSchema.parse(payload);
};

export const updateCollaborator = async (
  repositoryId: string,
  userId: string,
  role: CollaboratorRole,
): Promise<Collaborator> => {
  const payload = await requestJson(
    `/api/v1/repos/${encodeURIComponent(repositoryId)}/collaborators/${encodeURIComponent(userId)}`,
    {
      method: 'PATCH',
      body: JSON.stringify({ role }),
      headers: mutationHeaders(),
    },
  );
  return collaboratorSchema.parse(payload);
};

export const removeCollaborator = async (
  repositoryId: string,
  userId: string,
): Promise<void> => {
  await requestJson(
    `/api/v1/repos/${encodeURIComponent(repositoryId)}/collaborators/${encodeURIComponent(userId)}`,
    { method: 'DELETE', headers: mutationHeaders() },
  );
};

export const archiveRepository = async (
  repositoryId: string,
): Promise<void> => {
  await requestJson(
    `/api/v1/repos/${encodeURIComponent(repositoryId)}/archive`,
    { method: 'POST', body: '{}', headers: mutationHeaders() },
  );
};

export const unarchiveRepository = async (
  repositoryId: string,
): Promise<void> => {
  await requestJson(
    `/api/v1/repos/${encodeURIComponent(repositoryId)}/unarchive`,
    { method: 'POST', body: '{}', headers: mutationHeaders() },
  );
};

export const transferRepository = async (
  repositoryId: string,
  userId: string,
): Promise<void> => {
  await requestJson(
    `/api/v1/repos/${encodeURIComponent(repositoryId)}/transfer`,
    {
      method: 'POST',
      body: JSON.stringify({ user_id: userId }),
      headers: mutationHeaders(),
    },
  );
};

export const deleteRepository = async (
  repositoryId: string,
  confirm: string,
): Promise<void> => {
  await requestJson(`/api/v1/repos/${encodeURIComponent(repositoryId)}`, {
    method: 'DELETE',
    body: JSON.stringify({ confirm }),
    headers: mutationHeaders(),
  });
};
