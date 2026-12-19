import { z } from 'zod';
import { mutationHeaders } from './csrf';
import { requestJson } from './request';

const schema = z.object({
  applicable: z.boolean(),
  policy: z.enum(['inherit', 'paused']),
  instance_deletion: z.enum(['open', 'paused']),
  effective_deletion: z.enum(['open', 'paused']),
}).transform(({ policy, ...view }) => ({ ...view, default: policy }));

export type TeamDeletionPolicy = z.infer<typeof schema>;

const path = (id: string) => `/api/v1/teams/${encodeURIComponent(id)}/deletion-policy`;
export async function getTeamDeletionPolicy(id: string): Promise<TeamDeletionPolicy> {
  return schema.parse(await requestJson(path(id), { cache: 'no-store' }));
}

export async function updateTeamDeletionPolicy(id: string, value: TeamDeletionPolicy['default']): Promise<TeamDeletionPolicy> {
  return schema.parse(await requestJson(path(id), { method: 'PUT', headers: mutationHeaders(), body: JSON.stringify({ policy: value }) }));
}
