import { mutationHeaders } from './csrf';
import { requestJson } from './request';
import { repositoryResponseSchema, type RepositoryResponse } from './repos';

import type { RepositoryInitialization } from './repository-initialization';

export const createRepository = async (
  projectId: string,
  slug: string,
  visibility: 'public' | 'private',
  description?: string,
  initial?: RepositoryInitialization,
): Promise<RepositoryResponse> => {
  const payload = await requestJson(`/api/v1/projects/${projectId}/repos`, {
    method: 'POST',
    body: JSON.stringify({
      slug,
      visibility,
      description,
      initialize_readme: initial?.initializeReadme || undefined,
      license: initial?.license || undefined,
    }),
    headers: mutationHeaders(),
  });
  return repositoryResponseSchema.parse(payload);
};
