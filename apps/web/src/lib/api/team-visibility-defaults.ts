import { z } from 'zod';
import { mutationHeaders } from './csrf';
import { requestJson } from './request';

const schema = z.object({
  default: z.enum(['inherit', 'public', 'private']),
  instance_visibility: z.enum(['public', 'private']),
  effective_visibility: z.enum(['public', 'private']),
  require_private: z.boolean().default(false),
});

export type TeamVisibilityDefaults = z.infer<typeof schema>;

const path = (id: string) => `/api/v1/teams/${encodeURIComponent(id)}/visibility-defaults`;
export async function getTeamVisibilityDefaults(id: string): Promise<TeamVisibilityDefaults> {
  return schema.parse(await requestJson(path(id), { cache: 'no-store' }));
}

export async function updateTeamVisibilityDefaults(id: string, value: TeamVisibilityDefaults['default'], requirePrivate?: boolean): Promise<TeamVisibilityDefaults> {
  return schema.parse(await requestJson(path(id), { method: 'PUT', headers: mutationHeaders(), body: JSON.stringify({ default: value, require_private: requirePrivate }) }));
}
