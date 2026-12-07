import { z } from 'zod';
import { mutationHeaders } from './csrf';
import { requestJson } from './request';

const tokenSchema = z.object({
  id: z.uuid(),
  name: z.string(),
  created_at: z.string(),
  expires_at: z.string(),
  revoked_at: z.string().nullable(),
});
const listingSchema = z.object({
  tokens: z.array(tokenSchema),
  can_create: z.boolean(),
});
const createdSchema = tokenSchema.extend({ token: z.string().min(1) });
export type RepositoryAccessToken = z.infer<typeof tokenSchema>;
export type RepositoryAccessTokenListing = z.infer<typeof listingSchema>;
const path = (id: string) => `/api/v1/repos/${encodeURIComponent(id)}/access-tokens`;

export async function listAccessTokens(id: string, signal?: AbortSignal) {
  return listingSchema.parse(await requestJson(path(id), { signal }));
}

export async function createAccessToken(id: string, name: string, expiresInDays: number) {
  return createdSchema.parse(await requestJson(path(id), {
    method: 'POST',
    headers: mutationHeaders(),
    body: JSON.stringify({ name, expires_in_days: expiresInDays }),
  }));
}

export async function revokeAccessToken(id: string, tokenId: string) {
  await requestJson(`${path(id)}/${encodeURIComponent(tokenId)}`, {
    method: 'DELETE',
    headers: mutationHeaders(),
  });
}
