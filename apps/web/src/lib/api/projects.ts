import { z } from 'zod';

import { requestJson } from './request';

export const projectResponseSchema = z.object({
  id: z.uuid(),
  organisation_id: z.uuid(),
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
  organisation_name: z.string().min(1),
  organisation_slug: z.string().min(1),
  personal_default: z.boolean(),
});

export type RepositoryDestination = z.infer<typeof repositoryDestinationSchema>;

export const fetchRepositoryDestinations = async (signal?: AbortSignal): Promise<RepositoryDestination[]> => {
  const payload = await requestJson('/api/v1/user/repository-destinations', { signal });
  return z.array(repositoryDestinationSchema).parse(payload);
};
