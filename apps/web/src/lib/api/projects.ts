import { z } from 'zod';

import { mutationHeaders } from './csrf';
import { requestJson } from './request';

export const projectResponseSchema = z.object({
  id: z.uuid(),
  team_id: z.uuid(),
  name: z.string().min(1),
  slug: z.string().min(1),
  created_at: z.string(),
});

export const userProjectsResponseSchema = z.array(projectResponseSchema);

export type ProjectResponse = z.infer<typeof projectResponseSchema>;
export type UserProjectsResponse = z.infer<typeof userProjectsResponseSchema>;
export type Project = ProjectResponse;

export const fetchUserProjects = async (): Promise<UserProjectsResponse> => {
  const payload = await requestJson('/api/v1/user/projects');
  return userProjectsResponseSchema.parse(payload);
};

export const fetchUserDefaultProject = async (): Promise<ProjectResponse> => {
  const payload = await requestJson('/api/v1/user/default-project');
  return projectResponseSchema.parse(payload);
};

const repositoryDestinationSchema = projectResponseSchema.extend({
  team_name: z.string().min(1),
  team_slug: z.string().min(1),
  personal_default: z.boolean(),
  default_visibility: z.enum(['public', 'private']).optional(),
  require_private: z.boolean().optional(),
  governing_access_group_id: z.uuid().optional(),
  governing_access_group_name: z.string().optional(),
});

export type RepositoryDestination = z.infer<typeof repositoryDestinationSchema>;

export const fetchRepositoryDestinations = async (signal?: AbortSignal): Promise<RepositoryDestination[]> => {
  const payload = await requestJson('/api/v1/user/repository-destinations', { signal });
  return z.array(repositoryDestinationSchema).parse(payload);
};

const projectCollection = (id: string) => `/api/v1/teams/${encodeURIComponent(id)}/projects`;
export async function fetchTeamProjects(id: string, signal?: AbortSignal): Promise<Project[]> {
  return userProjectsResponseSchema.parse(await requestJson(projectCollection(id), { signal, cache: 'no-store' }));
}

export async function createTeamProject(id: string, name: string, slug: string): Promise<Project> {
  return projectResponseSchema.parse(await requestJson(projectCollection(id), {
    method: 'POST', headers: mutationHeaders(), body: JSON.stringify({ name, slug }),
  }));
}
