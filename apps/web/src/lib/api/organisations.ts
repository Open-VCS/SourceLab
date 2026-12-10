import { z } from 'zod';
import { mutationHeaders } from './csrf';
import { requestJson } from './request';

export const editableOrganisationRoles = ['guest', 'reporter', 'developer', 'maintainer'] as const;
export type EditableOrganisationRole = typeof editableOrganisationRoles[number];

const organisation = z.object({
  id: z.uuid(), slug: z.string(), name: z.string(), created_at: z.string(),
});
const membership = z.object({
  id: z.uuid(), organisation_id: z.uuid(), user_id: z.uuid(),
  username: z.string().optional(), active: z.boolean().optional(), role: z.enum([...editableOrganisationRoles, 'owner']), created_at: z.string(),
});
export type Organisation = z.infer<typeof organisation>;
export type OrganisationMembership = z.infer<typeof membership>;

const collection = '/api/v1/organisations';
const endpoint = (id: string) => `${collection}/${encodeURIComponent(id)}`;
const members = (id: string) => `${endpoint(id)}/members`;
const member = (id: string, membershipId: string) => `${members(id)}/${encodeURIComponent(membershipId)}`;
const write = (method: 'POST' | 'PUT', payload: object) =>
  ({ method, cache: 'no-store' as const, headers: mutationHeaders(), body: JSON.stringify(payload) });

export async function createOrganisation(name: string, slug: string) {
  return organisation.parse(await requestJson(collection, write('POST', { name, slug })));
}

export async function fetchOwnedOrganisations(signal?: AbortSignal) {
  return z.array(organisation).parse(await requestJson(`${collection}?ownership=owned`, { cache: 'no-store', signal }));
}

export async function fetchOrganisation(id: string) {
  return organisation.parse(await requestJson(endpoint(id), { cache: 'no-store' }));
}

export async function fetchOrganisationMembers(id: string) {
  return z.array(membership).parse(await requestJson(members(id), { cache: 'no-store' }));
}

export async function addOrganisationMember(id: string, username: string, role: EditableOrganisationRole) {
  return membership.parse(await requestJson(members(id), write('POST', { username, role })));
}

export async function changeOrganisationMemberRole(id: string, membershipId: string, role: EditableOrganisationRole) {
  return membership.parse(await requestJson(member(id, membershipId), write('PUT', { role })));
}

export async function removeOrganisationMember(id: string, membershipId: string) {
  await requestJson(member(id, membershipId), { method: 'DELETE', cache: 'no-store', headers: mutationHeaders() });
}

export async function transferOrganisationOwnership(id: string, membershipId: string, username: string) {
  return z.object({ previous_owner: membership, new_owner: membership }).parse(
    await requestJson(`${endpoint(id)}/ownership-transfer`, write('POST', { membership_id: membershipId, confirm_username: username })),
  );
}

const team = z.object({
  id: z.uuid(), name: z.string(), revision: z.uuid(),
  membership_ids: z.array(z.uuid()), repository_ids: z.array(z.uuid()),
  owner_membership_id: z.uuid().nullish(), creator_user_id: z.uuid().nullish(),
  governed_repository_count: z.number().int().nonnegative().optional(),
});
const teamRepository = z.object({
  id: z.uuid(), slug: z.string(), project: z.string(), generation: z.number().int().nonnegative(),
});
const teamsIndex = z.object({ teams: z.array(team), repositories: z.array(teamRepository) });
export type OrganisationTeam = z.infer<typeof team>;
export type OrganisationTeamRepository = z.infer<typeof teamRepository>;
const teamsEndpoint = (id: string) => `${endpoint(id)}/teams`;

export async function fetchOrganisationTeams(id: string, ownedOnly = false) {
  return teamsIndex.parse(await requestJson(`${teamsEndpoint(id)}${ownedOnly ? '?ownership=owned' : ''}`, { cache: 'no-store' }));
}
export async function saveOrganisationTeam(
  id: string, name: string, membershipIds: string[], repositories: OrganisationTeamRepository[], existing?: OrganisationTeam,
  ownerMembershipId?: string,
) {
  const url = existing ? `${teamsEndpoint(id)}/${encodeURIComponent(existing.id)}` : teamsEndpoint(id);
  return team.parse(await requestJson(url, write(existing ? 'PUT' : 'POST', {
    name, membership_ids: membershipIds, repositories: repositories.map(({ id, generation }) => ({ id, generation })),
    ...(existing && { revision: existing.revision }),
    ...(ownerMembershipId && { owner_membership_id: ownerMembershipId }),
  })));
}
export async function renameOwnedOrganisationTeam(id: string, name: string, teamToRename: OrganisationTeam) {
  const url = `${teamsEndpoint(id)}/${encodeURIComponent(teamToRename.id)}/name`;
  return team.parse(await requestJson(url, {
    method: 'PATCH', cache: 'no-store', headers: mutationHeaders(), body: JSON.stringify({ name, revision: teamToRename.revision }),
  }));
}

export async function deleteOrganisationTeam(id: string, team: OrganisationTeam) {
  const url = `${teamsEndpoint(id)}/${encodeURIComponent(team.id)}?revision=${encodeURIComponent(team.revision)}`;
  await requestJson(url, { method: 'DELETE', cache: 'no-store', headers: mutationHeaders() });
}

const profileRepository = z.object({ id: z.uuid(), title: z.string(), description: z.string().optional(), href: z.string() });
const organisationProfile = z.object({
  name: z.string(),
  slug: z.string(),
  view: z.enum(['member', 'public']),
  member_organisation_id: z.uuid().optional(),
  can_publish: z.boolean().optional(),
  can_create_project: z.boolean().optional(),
  published: z.boolean().optional(),
  repositories: z.array(profileRepository),
  readme_repository: profileRepository.optional(),
  next_offset: z.number().int().nonnegative().nullable(),
});
export type OrganisationProfile = z.infer<typeof organisationProfile>;

export async function fetchOrganisationProfile(slug: string, publicView: boolean, offset: number, signal?: AbortSignal) {
  const query = new URLSearchParams({ offset: String(offset) });
  if (publicView) query.set('view', 'public');
  const path = `/api/v1/organisation-profiles/${encodeURIComponent(slug)}?${query}`;
  const result = await fetch(path, { cache: 'no-store', credentials: 'same-origin', signal });
  if (result.status === 404) return undefined;
  if (!result.ok) throw new Error('Could not load the organisation.');
  return organisationProfile.parse(await result.json());
}

export async function setOrganisationProfileVisibility(id: string, published: boolean) {
  await requestJson(`${endpoint(id)}/profile-visibility`, write('PUT', { published }));
}
