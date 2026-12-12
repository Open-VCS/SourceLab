import { z } from 'zod';
import { mutationHeaders } from './csrf';
import { readWithDeadline } from './read-deadline';
import { requestJson } from './request';

const endpoint = '/api/v1/admin/registration-invitations';
const inviteSchema = z.object({
  id: z.uuid(),
  email: z.string().min(1),
  status: z.enum(['active', 'used', 'revoked', 'expired']),
  created_unix: z.int().positive(),
  expires_unix: z.int().positive(),
});
const listSchema = z.object({
  items: z.array(inviteSchema).max(30),
  next_before: z.uuid().nullable(),
  public_registration: z.boolean(),
  invitations_enabled: z.boolean(),
});
const createdSchema = inviteSchema.extend({ code: z.string().regex(/^[A-Za-z0-9_-]{43}$/) });

export type RegistrationInvite = z.infer<typeof inviteSchema>;
export type RegistrationInviteList = z.infer<typeof listSchema>;
export type CreatedRegistrationInvite = z.infer<typeof createdSchema>;

export function listRegistrationInvites(before: string | null = null): Promise<RegistrationInviteList> {
  const path = before ? `${endpoint}?${new URLSearchParams({ before })}` : endpoint;
  return readWithDeadline(
    async (signal) => listSchema.parse(await requestJson(path, { signal, cache: 'no-store', errorLabel: 'Registration invitations API' })),
    'VersionLab did not respond to the invitation list request.',
  );
}
export async function createRegistrationInvite(email: string): Promise<CreatedRegistrationInvite> {
  return createdSchema.parse(await requestJson(endpoint, {
    method: 'POST', headers: mutationHeaders(), body: JSON.stringify({ email }), errorLabel: 'Registration invitations API',
  }));
}
export async function revokeRegistrationInvite(id: string): Promise<void> {
  await requestJson(`${endpoint}/${encodeURIComponent(id)}`, {
    method: 'DELETE', headers: mutationHeaders(), errorLabel: 'Registration invitations API',
  });
}
