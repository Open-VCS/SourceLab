import { z } from 'zod';
import { mutationHeaders } from './csrf';
import { requestJson } from './request';

const tokenInfo = z.object({
  id: z.uuid(), context: z.string(), created_at: z.number().int().positive(), expires_at: z.number().int().positive(),
});
const createdToken = tokenInfo.extend({ token: z.string().startsWith('sl_status_') });
const report = z.object({
  context: z.string(), state: z.enum(['pending', 'running', 'success', 'failure', 'cancelled']),
  description: z.string(), target_url: z.string().regex(/^(?:https:\/\/[^\s]+)?$/), updated_at: z.number().int().positive(),
});
const reportPage = z.object({ revision: z.string().regex(/^[a-f0-9]{64}$/), items: z.array(report) });
export type StatusCredential = z.infer<typeof tokenInfo>;
export type RevisionStatus = z.infer<typeof report>;
const credentials = (id: string) => `/api/v1/repos/${encodeURIComponent(id)}/revision-status-credentials`;

export async function fetchStatusCredentials(id: string, signal?: AbortSignal) {
  return z.array(tokenInfo).parse(await requestJson(credentials(id), { cache: 'no-store', signal }));
}

export async function createStatusCredential(id: string, context: string, days: number) {
  return createdToken.parse(await requestJson(credentials(id), {
    method: 'POST', cache: 'no-store', headers: mutationHeaders(), body: JSON.stringify({ context, expires_in_days: days }),
  }));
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
  if (result.revision !== revision.toLowerCase()) throw Error('SourceLab returned statuses for a different revision.');
  return result;
}
