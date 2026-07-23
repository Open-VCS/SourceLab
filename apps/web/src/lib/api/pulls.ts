import { z } from 'zod';

export const pullRequestResponseSchema = z.object({
  id: z.uuid(),
  repository_id: z.uuid(),
  title: z.string().min(1),
  description: z.string(),
  state: z.string().min(1),
  author_id: z.uuid(),
  source_branch: z.string(),
  target_branch: z.string(),
  created_at: z.string(),
  updated_at: z.string(),
});

export const userPullsResponseSchema = z.array(pullRequestResponseSchema);

export type PullRequestResponse = z.infer<typeof pullRequestResponseSchema>;
export type UserPullsResponse = z.infer<typeof userPullsResponseSchema>;
export type PullRequest = PullRequestResponse;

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
        : `Pull request API returned ${response.status}`,
    );
  }

  if (response.status === 204) {
    return undefined;
  }

  return response.json();
};

export const fetchUserPulls = async (): Promise<UserPullsResponse> => {
  const payload = await requestJson('/api/v1/user/pulls');
  return userPullsResponseSchema.parse(payload);
};
