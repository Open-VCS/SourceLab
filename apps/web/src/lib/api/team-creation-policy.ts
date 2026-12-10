import { z } from 'zod';
import { mutationHeaders } from './csrf';
import { requestJson } from './request';

const schema = z.object({
  team_id: z.union([z.uuid(), z.literal('')]),
  revision: z.union([z.uuid(), z.literal('')]),
  can_choose_team: z.boolean(),
  teams: z.array(z.object({ id: z.uuid(), name: z.string() })),
  eligible_members: z.array(z.object({ id: z.uuid(), username: z.string() })),
  allowed_membership_ids: z.array(z.uuid()),
});
export type TeamCreationPolicy = z.infer<typeof schema>;
const endpoint = (org: string, project: string) => `/api/v1/organisations/${encodeURIComponent(org)}/projects/${encodeURIComponent(project)}/repository-creation-policy`;

export async function fetchTeamCreationPolicy(org: string, project: string, team?: string, signal?: AbortSignal) {
  const path = endpoint(org, project) + (team ? `?team_id=${encodeURIComponent(team)}` : '');
  return schema.parse(await requestJson(path, { signal, cache: 'no-store' }));
}

export async function saveTeamCreationPolicy(org: string, project: string, team: string, revision: string, members: string[]) {
  await requestJson(endpoint(org, project), {
    method: 'PUT', headers: mutationHeaders(), body: JSON.stringify({ team_id: team, revision, allowed_membership_ids: members }),
  });
}
