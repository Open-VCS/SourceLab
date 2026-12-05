import { z } from 'zod';

import { requestJson } from './request';

export const repositoryResponseSchema = z.object({
  id: z.uuid(),
  project_id: z.uuid(),
  owner: z.string().min(1),
  slug: z.string().min(1),
  description: z.string(),
  visibility: z.string().min(1),
  archived: z.boolean(),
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
  const payload = await requestJson(`/api/v1/repos/by-path/${owner}/${slug}`);
  return repositoryResponseSchema.parse(payload);
};
