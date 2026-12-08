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
  username: z.string().optional(), role: z.enum([...editableOrganisationRoles, 'owner']), created_at: z.string(),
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
