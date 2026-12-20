import { z } from 'zod';
import { mutationHeaders } from './csrf';
import { requestJson } from './request';

export const maxTeamRepositoryLimit = 100000;
const limit = z.int().min(0).max(maxTeamRepositoryLimit);
const schema = z.object({
  applicable: z.boolean(),
  local: limit,
  instance: limit,
  effective: limit,
  used: z.int().nonnegative(),
});

export type TeamRepositoryQuota = z.infer<typeof schema>;

const path = (id: string) => `/api/v1/teams/${encodeURIComponent(id)}/repository-quota`;

export async function getTeamRepositoryQuota(id: string, signal: AbortSignal): Promise<TeamRepositoryQuota> {
  return schema.parse(await requestJson(path(id), { cache: 'no-store', signal }));
}

export async function saveTeamRepositoryQuota(id: string, limit: number, signal: AbortSignal): Promise<TeamRepositoryQuota> {
  return schema.parse(await requestJson(path(id), {
    method: 'PUT', headers: mutationHeaders(), body: JSON.stringify({ limit }), signal,
  }));
}
