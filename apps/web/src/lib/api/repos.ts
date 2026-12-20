import { z } from 'zod';

import { repositoryIconVersionSchema } from './repository-icon';
import { requestJson } from './request';
import { readWithDeadline } from './read-deadline';

export const repositoryResponseSchema = z.object({
  id: z.uuid(),
  project_id: z.uuid(),
  owner: z.string().min(1),
  slug: z.string().min(1),
  description: z.string(),
  website: z.string().optional(),
  topics: z.array(z.string()).optional(),
  icon_version: repositoryIconVersionSchema.optional(),
  visibility: z.string().min(1),
  public_code_cache: z.boolean().optional(),
  archived: z.boolean(),
  template_available: z.boolean().optional(),
  issues_enabled: z.boolean(),
  pulls_enabled: z.boolean(),
  provisioning_state: z.string().min(1),
  lore_remote_name: z.string().min(1),
  created_at: z.string(),
  lore_remote_url: z.string().nullable(),
});

export const userReposResponseSchema = z.array(repositoryResponseSchema);

export type RepositoryResponse = z.infer<typeof repositoryResponseSchema>;
export type UserReposResponse = z.infer<typeof userReposResponseSchema>;
export type Repository = RepositoryResponse;

export const fetchUserRepos = async (): Promise<UserReposResponse> => {
  const payload = await requestJson('/api/v1/user/repos');
  return userReposResponseSchema.parse(payload);
};

export const fetchRepository = async (
  id: string,
): Promise<RepositoryResponse> => {
  const payload = await requestJson(`/api/v1/repos/${id}`);
  return repositoryResponseSchema.parse(payload);
};

export const fetchRepositoryByOwnerAndSlug = async (
  owner: string,
  slug: string,
): Promise<RepositoryResponse> => {
  const path = `/api/v1/repos/by-path/${encodeURIComponent(owner)}/${encodeURIComponent(slug)}`;
  const payload = await readWithDeadline(
    (signal) => requestJson(path, { signal }),
    'SourceLab did not respond to the repository lookup.',
  );
  return repositoryResponseSchema.parse(payload);
};

const repositoryOpenCounts = z.object({
  open_issues: z.int().nonnegative().nullable(),
  open_pull_requests: z.int().nonnegative().nullable(),
});
export type RepositoryOpenCounts = z.infer<typeof repositoryOpenCounts>;

export async function fetchRepositoryOpenCounts(
  id: string,
  signal?: AbortSignal,
): Promise<RepositoryOpenCounts> {
  return repositoryOpenCounts.parse(
    await requestJson(`/api/v1/repos/${encodeURIComponent(id)}/open-counts`, {
      cache: 'no-store',
      signal,
    }),
  );
}

export async function publicRepositories(
  query: string,
  offset: number,
  signal: AbortSignal,
) {
  const params = new URLSearchParams({
    scope: 'public',
    q: query,
    offset: String(offset),
    limit: '21',
  });
  return userReposResponseSchema.parse(
    await requestJson(`/api/v1/search/repositories?${params}`, {
      signal,
      cache: 'no-store',
    }),
  );
}
