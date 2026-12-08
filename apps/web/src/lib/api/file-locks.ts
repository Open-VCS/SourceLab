import { z } from 'zod';
import { mutationHeaders } from './csrf';
import { requestJson } from './request';

const schema = z.object({
  branch: z.string(), revision: z.string(), locked: z.boolean(), owner: z.string().optional(),
  locked_at: z.number().int().optional(), held_by_you: z.boolean(), can_acquire: z.boolean(), can_release: z.boolean(),
});

export type FileLockState = z.infer<typeof schema>;
type Pin = { branch: string; revision: string; path: string };
const route = (repo: string) => `/api/v1/repos/${encodeURIComponent(repo)}/file-lock`;

export async function fetchFileLock(repo: string, pin: Pin): Promise<FileLockState> {
  return schema.parse(await requestJson(`${route(repo)}?${new URLSearchParams(pin)}`, { cache: 'no-store' }));
}

export async function updateFileLock(repo: string, pin: Pin, action: 'acquire' | 'release'): Promise<FileLockState> {
  return schema.parse(await requestJson(route(repo), {
    method: 'POST',
    headers: mutationHeaders(),
    body: JSON.stringify({ ...pin, action }),
  }));
}
