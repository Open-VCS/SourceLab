import { z } from 'zod';
import { mutationHeaders } from './csrf';
import { requestJson } from './request';

const schema = z.object({
  access_group_id: z.union([z.uuid(), z.literal('')]),
  revision: z.union([z.uuid(), z.literal('')]),
  can_choose_access_group: z.boolean(),
  access_groups: z.array(z.object({ id: z.uuid(), name: z.string() })),
  eligible_members: z.array(z.object({ id: z.uuid(), username: z.string() })),
  allowed_membership_ids: z.array(z.uuid()),
});
export type AccessGroupCreationPolicy = z.infer<typeof schema>;
const endpoint = (teamId: string, project: string) => `/api/v1/teams/${encodeURIComponent(teamId)}/projects/${encodeURIComponent(project)}/repository-creation-policy`;

export async function fetchAccessGroupCreationPolicy(teamId: string, project: string, team?: string, signal?: AbortSignal) {
  const path = endpoint(teamId, project) + (team ? `?access_group_id=${encodeURIComponent(team)}` : '');
  return schema.parse(await requestJson(path, { signal, cache: 'no-store' }));
}

export async function saveAccessGroupCreationPolicy(teamId: string, project: string, team: string, revision: string, members: string[]) {
  await requestJson(endpoint(teamId, project), {
    method: 'PUT', headers: mutationHeaders(), body: JSON.stringify({ access_group_id: team, revision, allowed_membership_ids: members }),
  });
}
