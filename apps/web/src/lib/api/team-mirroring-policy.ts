import { z } from 'zod';
import { mutationHeaders } from './csrf';
import { requestJson } from './request';

const schema = z.object({
  policy: z.enum(['inherit', 'paused']),
  instance_mirroring: z.enum(['open', 'paused']),
  effective_mirroring: z.enum(['open', 'paused']),
}).transform(({ policy, ...view }) => ({ ...view, default: policy }));

export type TeamMirroringPolicy = z.infer<typeof schema>;

const path = (id: string) => `/api/v1/teams/${encodeURIComponent(id)}/mirroring-policy`;
export async function getTeamMirroringPolicy(id: string): Promise<TeamMirroringPolicy> {
  return schema.parse(await requestJson(path(id), { cache: 'no-store' }));
}

export async function updateTeamMirroringPolicy(id: string, value: TeamMirroringPolicy['default']): Promise<TeamMirroringPolicy> {
  return schema.parse(await requestJson(path(id), { method: 'PUT', headers: mutationHeaders(), body: JSON.stringify({ policy: value }) }));
}
