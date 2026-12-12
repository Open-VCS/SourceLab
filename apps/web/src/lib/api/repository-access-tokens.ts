import { z } from 'zod';
import { mutationHeaders } from './csrf';
import { requestJson } from './request';

const tokenMode = z.enum(['read', 'mirror_write']);
export type RepositoryTokenMode = z.infer<typeof tokenMode>;

const tokenSchema = z.object({
  id: z.uuid(),
  name: z.string(),
  mode: tokenMode.default('read'),
  created_at: z.string(),
  expires_at: z.string(),
  revoked_at: z.string().nullable(),
});
const listingSchema = z.object({
  tokens: z.array(tokenSchema),
  can_create: z.boolean(),
  max_expiry_days: z.int().min(1).max(365).default(365),
  registry_available: z.boolean().default(false),
  can_create_mirror_write: z.boolean().default(false),
});
const createdSchema = tokenSchema.extend({ token: z.string().min(1) });
export type RepositoryAccessToken = z.infer<typeof tokenSchema>;
export type RepositoryAccessTokenListing = z.infer<typeof listingSchema>;
const path = (id: string) => `/api/v1/repos/${encodeURIComponent(id)}/access-tokens`;

export async function listAccessTokens(id: string, signal?: AbortSignal) {
  return listingSchema.parse(await requestJson(path(id), { signal }));
}

export async function createAccessToken(id: string, name: string, expiresInDays: number, mode: RepositoryTokenMode = 'read') {
  return createdSchema.parse(await requestJson(path(id), {
    method: 'POST',
    headers: mutationHeaders(),
    body: JSON.stringify({ name, expires_in_days: expiresInDays, ...(mode === 'read' ? {} : { mode }) }),
  }));
}

export async function revokeAccessToken(id: string, tokenId: string) {
  await requestJson(`${path(id)}/${encodeURIComponent(tokenId)}`, {
    method: 'DELETE',
    headers: mutationHeaders(),
  });
}
