import { z } from 'zod';
import { mutationHeaders } from './csrf';
import { requestJson } from './request';

const endpoint = '/api/v1/admin/teams';
const teamSchema = z.object({
  id: z.uuid(), name: z.string(), revision: z.uuid(), organisation_id: z.uuid(),
  organisation: z.string(), organisation_slug: z.string(), owner_membership_id: z.uuid().nullable(),
  owner_username: z.string().nullable(), owner_active: z.boolean(), member_count: z.number().int().nonnegative(),
  active_member_count: z.number().int().nonnegative(), repository_count: z.number().int().nonnegative(),
});
const pageSchema = z.object({ items: z.array(teamSchema), next_after: z.uuid().nullable() });
const memberSchema = z.object({ membership_id: z.uuid(), username: z.string() });
const ownersSchema = z.object({ revision: z.uuid(), items: z.array(memberSchema) });
export type AdminTeam = z.infer<typeof teamSchema>;
export type TeamOwnerOption = z.infer<typeof memberSchema>;
type TeamChange = { name: string } | { owner_membership_id: string };

export async function listAdminTeams(search: string, after: string | null = null, signal?: AbortSignal) {
  const query = new URLSearchParams();
  if (search) query.set('q', search);
  if (after) query.set('after', after);
  return pageSchema.parse(await requestJson(`${endpoint}?${query}`, { signal, cache: 'no-store' }));
}

export async function teamOwnerOptions(id: string, signal?: AbortSignal) {
  return ownersSchema.parse(await requestJson(`${endpoint}/${encodeURIComponent(id)}/owners`, { signal, cache: 'no-store' }));
}

export async function updateAdminTeam(team: AdminTeam, change: TeamChange) {
  return teamSchema.parse(await requestJson(`${endpoint}/${encodeURIComponent(team.id)}`, {
    method: 'PATCH', headers: mutationHeaders(), body: JSON.stringify({ revision: team.revision, ...change }),
  }));
}
