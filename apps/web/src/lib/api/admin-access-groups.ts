import { z } from 'zod';
import { mutationHeaders } from './csrf';
import { requestErrorWithStatus, requestJson } from './request';

const endpoint = '/api/v1/admin/access-groups';
const accessGroupSchema = z.object({
  id: z.uuid(), name: z.string(), revision: z.uuid(), team_id: z.uuid(),
  team: z.string(), team_slug: z.string(), owner_membership_id: z.uuid().nullable(),
  owner_username: z.string().nullable(), owner_active: z.boolean(), member_count: z.number().int().nonnegative(),
  active_member_count: z.number().int().nonnegative(), repository_count: z.number().int().nonnegative(),
});
const pageSchema = z.object({ items: z.array(accessGroupSchema), next_after: z.uuid().nullable() });
const memberSchema = z.object({ membership_id: z.uuid(), username: z.string() });
const ownersSchema = z.object({ revision: z.uuid(), items: z.array(memberSchema) });
export type AdminAccessGroup = z.infer<typeof accessGroupSchema>;
export type AccessGroupOwnerOption = z.infer<typeof memberSchema>;
type AccessGroupChange = { name: string } | { owner_membership_id: string };

export async function listAdminAccessGroups(search: string, after: string | null = null, signal?: AbortSignal) {
  const query = new URLSearchParams();
  if (search) query.set('q', search);
  if (after) query.set('after', after);
  return pageSchema.parse(await requestJson(`${endpoint}?${query}`, { signal, cache: 'no-store' }));
}

export async function accessGroupOwnerOptions(id: string, signal?: AbortSignal) {
  return ownersSchema.parse(await requestJson(`${endpoint}/${encodeURIComponent(id)}/owners`, { signal, cache: 'no-store' }));
}

export async function updateAdminAccessGroup(team: AdminAccessGroup, change: AccessGroupChange) {
  return accessGroupSchema.parse(await requestJson(`${endpoint}/${encodeURIComponent(team.id)}`, {
    method: 'PATCH', headers: mutationHeaders(), body: JSON.stringify({ revision: team.revision, ...change }),
  }));
}

const historySchema = z.object({
  items: z.array(z.object({
    id: z.uuid(), action: z.enum(['rename', 'transfer_owner', 'repair_owner']),
    occurred_at: z.iso.datetime(), actor_id: z.uuid(), actor_username: z.string().nullable(),
  })),
  next_before: z.uuid().nullable(),
});
export type AccessGroupHistory = z.infer<typeof historySchema>;

export async function accessGroupHistory(id: string, before: string | null, signal: AbortSignal) {
  const suffix = before ? `?before=${encodeURIComponent(before)}` : '';
  return historySchema.parse(await requestJson(`${endpoint}/${encodeURIComponent(id)}/history${suffix}`, {
    signal, cache: 'no-store', createError: requestErrorWithStatus,
  }));
}
