import { z } from 'zod';
import { mutationHeaders } from './csrf';
import { requestJson } from './request';

const schema = z.object({
  default: z.enum(['inherit', 'enabled', 'disabled']),
  instance_enabled: z.boolean(),
  effective_enabled: z.boolean(),
});

export type TeamIssueDefaults = z.infer<typeof schema>;

const path = (id: string) => `/api/v1/teams/${encodeURIComponent(id)}/issue-defaults`;
export async function getTeamIssueDefaults(id: string): Promise<TeamIssueDefaults> {
  return schema.parse(await requestJson(path(id), { cache: 'no-store' }));
}

export async function updateTeamIssueDefaults(id: string, value: TeamIssueDefaults['default']): Promise<TeamIssueDefaults> {
  return schema.parse(await requestJson(path(id), { method: 'PUT', headers: mutationHeaders(), body: JSON.stringify({ default: value }) }));
}
