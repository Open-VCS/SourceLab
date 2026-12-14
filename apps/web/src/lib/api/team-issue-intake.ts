import { z } from 'zod';
import { mutationHeaders } from './csrf';
import { requestJson } from './request';

const schema = z.object({
  policy: z.enum(['inherit', 'paused']),
  instance_intake: z.enum(['open', 'paused']),
  effective_intake: z.enum(['open', 'paused']),
}).transform(({ policy, ...view }) => ({ ...view, default: policy }));

export type TeamIssueIntake = z.infer<typeof schema>;

const path = (id: string) => `/api/v1/teams/${encodeURIComponent(id)}/issue-intake`;
export async function getTeamIssueIntake(id: string): Promise<TeamIssueIntake> {
  return schema.parse(await requestJson(path(id), { cache: 'no-store' }));
}

export async function updateTeamIssueIntake(id: string, value: TeamIssueIntake['default']): Promise<TeamIssueIntake> {
  return schema.parse(await requestJson(path(id), { method: 'PUT', headers: mutationHeaders(), body: JSON.stringify({ policy: value }) }));
}
