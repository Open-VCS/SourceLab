import { z } from 'zod';
import { mutationHeaders } from './csrf';
import { requestJson } from './request';

const scope = z.enum(['repository:read', 'issues:read', 'pull_requests:read']);
const record = z.object({
  id: z.uuid(),
  repository_id: z.uuid(),
  name: z.string(),
  scopes: z.array(scope),
  created_at: z.number(),
  expires_at: z.number(),
  revoked_at: z.number(),
});
const issued = record.extend({ token: z.string().startsWith('sl_personal_api_') });
const listing = z.array(record);
const path = '/api/v1/auth/personal-api-tokens';

export type PersonalScope = z.infer<typeof scope>;
export type PersonalToken = z.infer<typeof record>;

export async function listPersonalTokens(signal?: AbortSignal) {
  return listing.parse(await requestJson(path, { signal, cache: 'no-store' }));
}

export async function createPersonalToken(data: {
  name: string;
  repository_id: string;
  scopes: PersonalScope[];
  expires_in_days: number;
}) {
  return issued.parse(await requestJson(path, {
    method: 'POST',
    headers: mutationHeaders(),
    body: JSON.stringify(data),
    cache: 'no-store',
  }));
}

export async function revokePersonalToken(id: string) {
  await requestJson(`${path}/${encodeURIComponent(id)}`, {
    method: 'DELETE',
    headers: mutationHeaders(),
    cache: 'no-store',
  });
}
