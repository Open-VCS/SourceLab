import { mutationHeaders } from './csrf';
import { requestJson } from './request';
import { repositoryResponseSchema, type RepositoryResponse } from './repos';

export const createRepository = async (
  projectId: string,
  slug: string,
  visibility: 'public' | 'private',
): Promise<RepositoryResponse> => {
  const payload = await requestJson(`/api/v1/projects/${projectId}/repos`, {
    method: 'POST',
    body: JSON.stringify({ slug, visibility }),
    headers: mutationHeaders(),
  });
  return repositoryResponseSchema.parse(payload);
};
