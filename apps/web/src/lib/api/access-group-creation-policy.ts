import { z } from 'zod';
import { mutationHeaders } from './csrf';
import { requestJson } from './request';
import { withQuery } from './repository-endpoint';

const schema = z.object({
  access_group_id: z.union([z.uuid(), z.literal('')]),
  revision: z.union([z.uuid(), z.literal('')]),
  can_choose_access_group: z.boolean(),
  access_groups: z.array(z.object({ id: z.uuid(), name: z.string() })),
  eligible_members: z.array(z.object({ id: z.uuid(), username: z.string() })),
  allowed_membership_ids: z.array(z.uuid()),
});
export type AccessGroupCreationPolicy = z.infer<typeof schema>;

type PolicyLocation = { teamId: string; project: string };
type FetchPolicyOptions = PolicyLocation & { team?: string; signal?: AbortSignal };
type SavePolicyOptions = PolicyLocation & { team: string; revision: string; members: string[] };

const endpoint = ({ teamId, project }: PolicyLocation) =>
  `/api/v1/teams/${encodeURIComponent(teamId)}/projects/${encodeURIComponent(project)}/repository-creation-policy`;

export async function fetchAccessGroupCreationPolicy({ teamId, project, team, signal }: FetchPolicyOptions) {
  const params = new URLSearchParams();
  if (team) params.set('access_group_id', team);
  return schema.parse(await requestJson(withQuery(endpoint({ teamId, project }), params), { signal, cache: 'no-store' }));
}

export async function saveAccessGroupCreationPolicy({ teamId, project, team, revision, members }: SavePolicyOptions) {
  await requestJson(endpoint({ teamId, project }), {
    method: 'PUT', headers: mutationHeaders(), body: JSON.stringify({ access_group_id: team, revision, allowed_membership_ids: members }),
  });
}
