import { z } from 'zod';
import { mutationHeaders } from './csrf';
import { readWithDeadline } from './read-deadline';
import { requestJson } from './request';

const capabilitySchema = z.object({
  target_is_actor: z.boolean().default(false),
  actor_can_reauthenticate: z.boolean(),
  actor_requires_factor: z.boolean(),
  target_has_local_password: z.boolean(),
  target_has_web_factor: z.boolean(),
  target_linked_provider: z.boolean(),
});
const endpoint = (id: string) => `/api/v1/admin/users/${encodeURIComponent(id)}/credentials`;
export type AdminCredentialCapabilities = z.infer<typeof capabilitySchema>;
type Proof = { current_password: string; code: string };
type Action = { username: string } | { email: string } | { new_password: string } | { disable_totp: true };

export async function readAdminAccountSecurity(id: string, cancel: AbortSignal): Promise<AdminCredentialCapabilities> {
  return capabilitySchema.parse(await readWithDeadline((deadline) =>
    requestJson(endpoint(id), { cache: 'no-store', signal: AbortSignal.any([cancel, deadline]), errorLabel: 'Account security API' }),
    'The account security settings did not respond.',
  ));
}

export async function changeAdminAccountSecurity(id: string, proof: Proof, action: Action): Promise<void> {
  await requestJson(endpoint(id), {
    method: 'PATCH', headers: mutationHeaders(), body: JSON.stringify({ ...proof, ...action }), errorLabel: 'Account security API',
  });
}
