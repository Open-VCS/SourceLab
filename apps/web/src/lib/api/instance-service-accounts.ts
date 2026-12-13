import { z } from 'zod';
import { mutationHeaders } from './csrf';
import { requestErrorWithStatus, requestJson } from './request';

const endpoint = '/api/v1/admin/service-accounts';
const accountSchema = z.object({
  id: z.uuid(), repository_id: z.uuid(), repository_slug: z.string(), repository_owner: z.string(),
  repository_archived: z.boolean(), name: z.string(), created_at: z.number().int(), disabled_at: z.number().int(),
});
const pageSchema = z.object({ items: z.array(accountSchema), next_after: z.uuid().nullable() });
export type ServiceAccount = z.infer<typeof accountSchema>;

export async function listServiceAccounts(search: string, after?: string, signal?: AbortSignal) {
  const params = new URLSearchParams();
  if (search) params.set('q', search);
  if (after) params.set('after', after);
  return pageSchema.parse(await requestJson(`${endpoint}?${params}`, { cache: 'no-store', signal, createError: requestErrorWithStatus }));
}

export async function createServiceAccount(repo: string, name: string) {
  const createdSchema = accountSchema.pick({ id: true, name: true, created_at: true, disabled_at: true });
  return createdSchema.parse(await requestJson(`${endpoint}/${encodeURIComponent(repo)}`, {
    method: 'POST', headers: mutationHeaders(), body: JSON.stringify({ name }), cache: 'no-store', createError: requestErrorWithStatus,
  }));
}

export async function disableServiceAccount(account: ServiceAccount) {
  await requestJson(`${endpoint}/${encodeURIComponent(account.repository_id)}/${encodeURIComponent(account.id)}/disable`, {
    method: 'POST', headers: mutationHeaders(), cache: 'no-store', createError: requestErrorWithStatus,
  });
}
