import { z } from 'zod';
import { mutationHeaders } from './csrf';
import { requestJson } from './request';

const tokenInfo = z.object({
  id: z.uuid(), context: z.string(), created_at: z.number().int().positive(), expires_at: z.number().int().positive(),
  service_identity_id: z.uuid().optional(),
});
const serviceIdentity = z.object({
  id: z.uuid(), name: z.string(), created_at: z.number().int().positive(), disabled_at: z.number().int().nonnegative(),
});
export type CIServiceIdentity = z.infer<typeof serviceIdentity>;
const createdToken = tokenInfo.extend({ token: z.string().startsWith('sl_status_') });
const report = z.object({
  context: z.string(), state: z.enum(['pending', 'running', 'success', 'failure', 'cancelled']),
  description: z.string(), target_url: z.string().regex(/^(?:https:\/\/[^\s]+)?$/), updated_at: z.number().int().positive(),
  service_identity_name: z.string().optional(),
});
const reportPage = z.object({ revision: z.string().regex(/^[a-f0-9]{64}$/), items: z.array(report) });
export type StatusCredential = z.infer<typeof tokenInfo>;
export type RevisionStatus = z.infer<typeof report>;
const identities = (id: string) => `/api/v1/repos/${encodeURIComponent(id)}/revision-status-identities`;
const credentials = (id: string) => `/api/v1/repos/${encodeURIComponent(id)}/revision-status-credentials`;

export async function fetchStatusCredentials(id: string, signal?: AbortSignal) {
  return z.array(tokenInfo).parse(await requestJson(credentials(id), { cache: 'no-store', signal }));
}

export async function createStatusCredential(id: string, context: string, days: number, identityId?: string) {
  return createdToken.parse(await requestJson(credentials(id), {
    method: 'POST', cache: 'no-store', headers: mutationHeaders(), body: JSON.stringify({ context, expires_in_days: days, ...(identityId ? { service_identity_id: identityId } : {}) }),
  }));
}

export async function fetchCIServiceIdentities(id: string, signal?: AbortSignal) {
  return z.array(serviceIdentity).parse(await requestJson(identities(id), { cache: 'no-store', signal }));
}

export async function createCIServiceIdentity(id: string, name: string) {
  return serviceIdentity.parse(await requestJson(identities(id), {
    method: 'POST', cache: 'no-store', headers: mutationHeaders(), body: JSON.stringify({ name }),
  }));
}

export async function disableCIServiceIdentity(id: string, identityId: string) {
  await requestJson(`${identities(id)}/${encodeURIComponent(identityId)}/disable`, {
    method: 'POST', cache: 'no-store', headers: mutationHeaders(),
  });
}

export async function revokeStatusCredential(id: string, credentialId: string) {
  await requestJson(`${credentials(id)}/${encodeURIComponent(credentialId)}`, {
    method: 'DELETE', cache: 'no-store', headers: mutationHeaders(),
  });
}

export async function fetchRevisionStatuses(id: string, revision: string, signal: AbortSignal) {
  const result = reportPage.parse(await requestJson(
    `/api/v1/repos/${encodeURIComponent(id)}/revision-statuses?revision=${encodeURIComponent(revision)}`,
    { cache: 'no-store', signal },
  ));
  if (result.revision !== revision.toLowerCase()) throw Error('VersionLab returned statuses for a different revision.');
  return result;
}
