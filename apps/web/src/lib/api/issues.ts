import { z } from 'zod';

export const issueResponseSchema = z.object({
  id: z.uuid(),
  repository_id: z.uuid(),
  title: z.string().min(1),
  body: z.string(),
  state: z.string().min(1),
  author_id: z.uuid(),
  created_at: z.string(),
  updated_at: z.string(),
});

export const userIssuesResponseSchema = z.array(issueResponseSchema);

export type IssueResponse = z.infer<typeof issueResponseSchema>;
export type UserIssuesResponse = z.infer<typeof userIssuesResponseSchema>;
export type Issue = IssueResponse;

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
        : `Issue API returned ${response.status}`,
    );
  }

  if (response.status === 204) {
    return undefined;
  }

  return response.json();
};

export const fetchUserIssues = async (): Promise<UserIssuesResponse> => {
  const payload = await requestJson('/api/v1/user/issues');
  return userIssuesResponseSchema.parse(payload);
};
