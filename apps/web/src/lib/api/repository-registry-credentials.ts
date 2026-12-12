import { z } from 'zod';
import { mutationHeaders } from './csrf';
import { requestJson } from './request';

const credential = z.object({
  id: z.uuid(),
  name: z.string(),
  may_push: z.boolean(),
  created_at: z.iso.datetime(),
  expires_at: z.iso.datetime(),
  revoked_at: z.iso.datetime().nullable(),
});
const listing = z.object({
  items: z.array(credential),
  next_offset: z.int().nonnegative().nullable(),
  origin: z.url({ protocol: /^https$/ }),
  namespace: z.string(),
  max_expiry_days: z.int().positive(),
  can_push: z.boolean(),
});
const issued = credential.extend({ secret: z.string().startsWith('slreg_') });
const path = (id: string) => `/api/v1/repos/${encodeURIComponent(id)}/registry-credentials`;
export type RegistryCredentialList = z.infer<typeof listing>;
export type RegistryCredential = z.infer<typeof credential>;
export type RegistryIssuedCredential = z.infer<typeof issued>;

export async function listRegistryCredentials(id: string, offset: number, signal?: AbortSignal) {
  return listing.parse(await requestJson(`${path(id)}?offset=${offset}`, { signal, cache: 'no-store' }));
}

export async function issueRegistryCredential(id: string, name: string, days: number, push: boolean) {
  return issued.parse(await requestJson(path(id), {
    method: 'POST', headers: mutationHeaders(), body: JSON.stringify({ name, expires_in_days: days, may_push: push }),
  }));
}

export async function revokeRegistryCredential(id: string, credentialId: string) {
  await requestJson(`${path(id)}/${encodeURIComponent(credentialId)}`, { method: 'DELETE', headers: mutationHeaders() });
}
