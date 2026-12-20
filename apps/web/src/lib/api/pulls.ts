import { z } from 'zod';
import { requestJson } from './request';
import { workNumberSchema } from './work-number';

export const pullRequestResponseSchema = z.object({
  id: z.uuid(),
  number: workNumberSchema,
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

export const fetchUserPulls = async (): Promise<UserPullsResponse> => {
  const payload = await requestJson('/api/v1/user/pulls', { errorLabel: 'Pull request API' });
  return userPullsResponseSchema.parse(payload);
};
