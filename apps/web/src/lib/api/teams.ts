import { z } from 'zod';
import { mutationHeaders } from './csrf';
import { requestJson } from './request';

export const editableTeamRoles = ['guest', 'reporter', 'developer', 'maintainer'] as const;
export type EditableTeamRole = typeof editableTeamRoles[number];

const team = z.object({
  id: z.uuid(), slug: z.string(), name: z.string(), created_at: z.string(),
});
const membership = z.object({
  id: z.uuid(), team_id: z.uuid(), user_id: z.uuid(),
  username: z.string().optional(), active: z.boolean().optional(), role: z.enum([...editableTeamRoles, 'owner']), created_at: z.string(),
});
export type Team = z.infer<typeof team>;
export type TeamMembership = z.infer<typeof membership>;

const collection = '/api/v1/teams';
const endpoint = (id: string) => `${collection}/${encodeURIComponent(id)}`;
const members = (id: string) => `${endpoint(id)}/members`;
const member = (id: string, membershipId: string) => `${members(id)}/${encodeURIComponent(membershipId)}`;
const write = (method: 'POST' | 'PUT', payload: object) =>
  ({ method, cache: 'no-store' as const, headers: mutationHeaders(), body: JSON.stringify(payload) });

export async function createTeam(name: string, slug: string) {
  return team.parse(await requestJson(collection, write('POST', { name, slug })));
}

export async function fetchOwnedTeams(signal?: AbortSignal) {
  return z.array(team).parse(await requestJson(`${collection}?ownership=owned`, { cache: 'no-store', signal }));
}

export async function fetchTeam(id: string) {
  return team.parse(await requestJson(endpoint(id), { cache: 'no-store' }));
}

export async function fetchTeamMembers(id: string) {
  return z.array(membership).parse(await requestJson(members(id), { cache: 'no-store' }));
}

export async function addTeamMember(id: string, username: string, role: EditableTeamRole) {
  return membership.parse(await requestJson(members(id), write('POST', { username, role })));
}

export async function changeTeamMemberRole(id: string, membershipId: string, role: EditableTeamRole) {
  return membership.parse(await requestJson(member(id, membershipId), write('PUT', { role })));
}

export async function removeTeamMember(id: string, membershipId: string) {
  await requestJson(member(id, membershipId), { method: 'DELETE', cache: 'no-store', headers: mutationHeaders() });
}

export async function transferTeamOwnership(id: string, membershipId: string, username: string) {
  return z.object({ previous_owner: membership, new_owner: membership }).parse(
    await requestJson(`${endpoint(id)}/ownership-transfer`, write('POST', { membership_id: membershipId, confirm_username: username })),
  );
}

const accessGroup = z.object({
  id: z.uuid(), name: z.string(), revision: z.uuid(),
  membership_ids: z.array(z.uuid()), repository_ids: z.array(z.uuid()),
  owner_membership_id: z.uuid().nullish(), creator_user_id: z.uuid().nullish(),
  governed_repository_count: z.number().int().nonnegative().optional(),
});
const accessGroupRepository = z.object({
  id: z.uuid(), slug: z.string(), project: z.string(), generation: z.number().int().nonnegative(),
});
const accessGroupsIndex = z.object({ access_groups: z.array(accessGroup), repositories: z.array(accessGroupRepository) });
export type AccessGroup = z.infer<typeof accessGroup>;
export type AccessGroupRepository = z.infer<typeof accessGroupRepository>;
const accessGroupsEndpoint = (id: string) => `${endpoint(id)}/access-groups`;

export async function fetchAccessGroups(id: string, ownedOnly = false) {
  return accessGroupsIndex.parse(await requestJson(`${accessGroupsEndpoint(id)}${ownedOnly ? '?ownership=owned' : ''}`, { cache: 'no-store' }));
}
export async function saveAccessGroup(
  id: string, name: string, membershipIds: string[], repositories: AccessGroupRepository[], existing?: AccessGroup,
  ownerMembershipId?: string,
) {
  const url = existing ? `${accessGroupsEndpoint(id)}/${encodeURIComponent(existing.id)}` : accessGroupsEndpoint(id);
  return accessGroup.parse(await requestJson(url, write(existing ? 'PUT' : 'POST', {
    name, membership_ids: membershipIds, repositories: repositories.map(({ id, generation }) => ({ id, generation })),
    ...(existing && { revision: existing.revision }),
    ...(ownerMembershipId && { owner_membership_id: ownerMembershipId }),
  })));
}
export async function renameOwnedAccessGroup(id: string, name: string, accessGroupToRename: AccessGroup) {
  const url = `${accessGroupsEndpoint(id)}/${encodeURIComponent(accessGroupToRename.id)}/name`;
  return accessGroup.parse(await requestJson(url, {
    method: 'PATCH', cache: 'no-store', headers: mutationHeaders(), body: JSON.stringify({ name, revision: accessGroupToRename.revision }),
  }));
}

export async function deleteAccessGroup(id: string, team: AccessGroup) {
  const url = `${accessGroupsEndpoint(id)}/${encodeURIComponent(team.id)}?revision=${encodeURIComponent(team.revision)}`;
  await requestJson(url, { method: 'DELETE', cache: 'no-store', headers: mutationHeaders() });
}

const profileRepository = z.object({ id: z.uuid(), title: z.string(), description: z.string().optional(), href: z.string() });
const teamProfile = z.object({
  name: z.string(),
  slug: z.string(),
  view: z.enum(['member', 'public']),
  member_team_id: z.uuid().optional(),
  can_publish: z.boolean().optional(),
  can_create_project: z.boolean().optional(),
  published: z.boolean().optional(),
  repositories: z.array(profileRepository),
  readme_repository: profileRepository.optional(),
  next_offset: z.number().int().nonnegative().nullable(),
});
export type TeamProfile = z.infer<typeof teamProfile>;

export async function fetchTeamProfile(slug: string, publicView: boolean, offset: number, signal?: AbortSignal) {
  const query = new URLSearchParams({ offset: String(offset) });
  if (publicView) query.set('view', 'public');
  const path = `/api/v1/team-profiles/${encodeURIComponent(slug)}?${query}`;
  const result = await fetch(path, { cache: 'no-store', credentials: 'same-origin', signal });
  if (result.status === 404) return undefined;
  if (!result.ok) throw new Error('Could not load the team.');
  return teamProfile.parse(await result.json());
}

export async function setTeamProfileVisibility(id: string, published: boolean) {
  await requestJson(`${endpoint(id)}/profile-visibility`, write('PUT', { published }));
}
