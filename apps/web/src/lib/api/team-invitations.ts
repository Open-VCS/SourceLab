import { z } from 'zod';
import { mutationHeaders } from './csrf';
import type { EditableTeamRole, AccessGroup } from './teams';
import { requestJson } from './request';

const invitation = z.object({
  id: z.uuid(), team_id: z.uuid(), team_name: z.string(),
  recipient: z.string(), inviter: z.string(), role: z.enum(['', 'guest', 'reporter', 'developer', 'maintainer']),
  access_group_id: z.union([z.uuid(), z.literal('')]), access_group_name: z.string(), expires_at: z.number().int(),
});
export type TeamInvitation = z.infer<typeof invitation>;

const inbox = '/api/v1/user/team-invitations';
const outbox = (id: string) => `/api/v1/teams/${encodeURIComponent(id)}/invitations`;

export async function fetchInvitations(id?: string) {
  return z.array(invitation).parse(await requestJson(id ? outbox(id) : inbox, { cache: 'no-store' }));
}

export async function sendTeamInvitation(id: string, username: string, role: EditableTeamRole, team?: AccessGroup) {
  await requestJson(outbox(id), {
    method: 'POST', headers: mutationHeaders(),
    body: JSON.stringify({ username, role, ...(team && { access_group_id: team.id, access_group_revision: team.revision }) }),
  });
}

export async function answerTeamInvitation(id: string, answer: 'accept' | 'decline') {
  const path = `${inbox}/${encodeURIComponent(id)}`;
  await requestJson(answer === 'accept' ? `${path}/accept` : path, {
    method: answer === 'accept' ? 'POST' : 'DELETE', headers: mutationHeaders(),
  });
}

export async function revokeTeamInvitation(teamId: string, id: string) {
  await requestJson(`${outbox(teamId)}/${encodeURIComponent(id)}`, { method: 'DELETE', headers: mutationHeaders() });
}
