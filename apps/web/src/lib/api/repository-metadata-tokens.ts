import { z } from 'zod';
import { mutationHeaders } from './csrf';
import { requestJson } from './request';

const token = z.object({
  id: z.uuid(),
  name: z.string(),
  scope: z.literal('repository:metadata:read'),
  created_at: z.number(),
  expires_at: z.number(),
  revoked_at: z.number(),
});

const listing = z.object({ tokens: z.array(token), can_create: z.boolean() });
const created = token.extend({ token: z.string().startsWith('sl_repo_metadata_') });
const path = (repoId: string) => `/api/v1/repos/${encodeURIComponent(repoId)}/metadata-tokens`;
export type MetadataToken = z.infer<typeof token>;

export async function listMetadataTokens(repoId: string, signal?: AbortSignal) {
  return listing.parse(await requestJson(path(repoId), { signal, cache: 'no-store' }));
}

export async function createMetadataToken(repoId: string, name: string, expiresInDays: number) {
  return created.parse(await requestJson(path(repoId), {
    method: 'POST', headers: mutationHeaders(), body: JSON.stringify({ name, expires_in_days: expiresInDays }),
  }));
}

export async function revokeMetadataToken(repoId: string, tokenId: string) {
  await requestJson(`${path(repoId)}/${encodeURIComponent(tokenId)}`, { method: 'DELETE', headers: mutationHeaders() });
}
