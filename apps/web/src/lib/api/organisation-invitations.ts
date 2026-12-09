import { z } from 'zod';
import { mutationHeaders } from './csrf';
import type { EditableOrganisationRole, OrganisationTeam } from './organisations';
import { requestJson } from './request';

const invitation = z.object({
  id: z.uuid(), organisation_id: z.uuid(), organisation_name: z.string(),
  recipient: z.string(), inviter: z.string(), role: z.enum(['', 'guest', 'reporter', 'developer', 'maintainer']),
  team_id: z.union([z.uuid(), z.literal('')]), team_name: z.string(), expires_at: z.number().int(),
});
export type OrganisationInvitation = z.infer<typeof invitation>;

const inbox = '/api/v1/user/organisation-invitations';
const outbox = (id: string) => `/api/v1/organisations/${encodeURIComponent(id)}/invitations`;

export async function fetchInvitations(id?: string) {
  return z.array(invitation).parse(await requestJson(id ? outbox(id) : inbox, { cache: 'no-store' }));
}

export async function sendOrganisationInvitation(id: string, username: string, role: EditableOrganisationRole, team?: OrganisationTeam) {
  await requestJson(outbox(id), {
    method: 'POST', headers: mutationHeaders(),
    body: JSON.stringify({ username, role, ...(team && { team_id: team.id, team_revision: team.revision }) }),
  });
}

export async function answerOrganisationInvitation(id: string, answer: 'accept' | 'decline') {
  const path = `${inbox}/${encodeURIComponent(id)}`;
  await requestJson(answer === 'accept' ? `${path}/accept` : path, {
    method: answer === 'accept' ? 'POST' : 'DELETE', headers: mutationHeaders(),
  });
}

export async function revokeOrganisationInvitation(org: string, id: string) {
  await requestJson(`${outbox(org)}/${encodeURIComponent(id)}`, { method: 'DELETE', headers: mutationHeaders() });
}
