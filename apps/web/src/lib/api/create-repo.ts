import { mutationHeaders } from './csrf';
import { requestJson } from './request';
import { repositoryResponseSchema, type RepositoryResponse } from './repos';

import type { RepositoryInitialization } from './repository-initialization';

type CreateRepositoryOptions = {
  projectId: string;
  slug: string;
  visibility: 'public' | 'private';
  description?: string;
  initial?: RepositoryInitialization;
  governingAccessGroupID?: string;
};

export const createRepository = async ({
  projectId,
  slug,
  visibility,
  description,
  initial,
  governingAccessGroupID,
}: CreateRepositoryOptions): Promise<RepositoryResponse> => {
  const payload = await requestJson(`/api/v1/projects/${encodeURIComponent(projectId)}/repos`, {
    method: 'POST',
    body: JSON.stringify({
      slug,
      visibility,
      description,
      initialize_readme: initial?.initializeReadme || undefined,
      license: initial?.license || undefined,
      governing_access_group_id: governingAccessGroupID,
    }),
    headers: mutationHeaders(),
  });
  return repositoryResponseSchema.parse(payload);
};
