import { z } from 'zod';

export const repositoryResponseSchema = z.object({
  id: z.uuid(),
  project_id: z.uuid(),
  slug: z.string().min(1),
  visibility: z.string().min(1),
  created_at: z.string(),
});

export const userReposResponseSchema = z.array(repositoryResponseSchema);

export type RepositoryResponse = z.infer<typeof repositoryResponseSchema>;
export type UserReposResponse = z.infer<typeof userReposResponseSchema>;
export type Repository = RepositoryResponse;

const apiErrorSchema = z.object({
  error: z.string().min(1),
});

interface RequestOptions extends RequestInit {
  allowNonOk?: boolean;
  rawResponse?: boolean;
}

const requestJson = async (
  path: string,
  options: RequestOptions = {},
): Promise<unknown> => {
  const { allowNonOk = false, rawResponse = false, ...init } = options;
  const response = await fetch(path, {
    credentials: 'same-origin',
    ...init,
    headers: {
      'Content-Type': 'application/json',
      ...init.headers,
    },
  });

  if (rawResponse) {
    return response;
  }

  if (!response.ok && !allowNonOk) {
    const body = await response.json().catch(() => null);
    const parsed = apiErrorSchema.safeParse(body);
    throw new Error(
      parsed.success
        ? parsed.data.error
        : `Repository API returned ${response.status}`,
    );
  }

  if (response.status === 204) {
    return undefined;
  }

  return response.json();
};

export const fetchUserRepos = async (): Promise<UserReposResponse> => {
  const payload = await requestJson('/api/v1/user/repos');
  return userReposResponseSchema.parse(payload);
};
