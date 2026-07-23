import { requestJson } from './request';
import { repositoryResponseSchema, type RepositoryResponse } from './repos';

const CSRF_COOKIE_NAME = 'sourcelab_csrf';

const readCsrfToken = (): string | undefined => {
  if (typeof document === 'undefined') return undefined;
  const match = document.cookie
    .split('; ')
    .find((pair) => pair.startsWith(`${CSRF_COOKIE_NAME}=`));
  return match?.split('=').slice(1).join('=');
};

export const createRepository = async (
  projectId: string,
  slug: string,
  visibility: 'public' | 'private',
): Promise<RepositoryResponse> => {
  const csrfToken = readCsrfToken();
  const payload = await requestJson(`/api/v1/projects/${projectId}/repos`, {
    method: 'POST',
    body: JSON.stringify({ slug, visibility }),
    headers: csrfToken ? { 'X-CSRF-Token': csrfToken } : {},
  });
  return repositoryResponseSchema.parse(payload);
};
