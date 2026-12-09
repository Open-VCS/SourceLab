import { z } from 'zod';
import { mutationHeaders } from './csrf';
import { requestJson } from './request';

const runner = z.object({
  id: z.uuid(), repository_id: z.uuid(), native_repository_id: z.string().regex(/^[a-f0-9]{32}$/),
  branch_id: z.string().regex(/^[a-f0-9]{32}$/), context: z.string(), expires_at: z.number().int().positive(),
});
const registration = runner.extend({ token: z.string().startsWith('sl_runner_') });
export type Runner = z.infer<typeof runner>;
const path = (repo: string) => `/api/v1/repos/${encodeURIComponent(repo)}/ci-runners`;
export async function listRunners(repo: string, signal?: AbortSignal) {
  return z.array(runner).parse(await requestJson(path(repo), { cache: 'no-store', signal }));
}
export async function registerRunner(repo: string, branch: string, context: string, days: number) {
  return registration.parse(await requestJson(path(repo), { method: 'POST', cache: 'no-store', headers: mutationHeaders(),
    body: JSON.stringify({ branch_id: branch, context, expires_in_days: days }) }));
}
export async function revokeRunner(repo: string, id: string) {
  await requestJson(`${path(repo)}/${encodeURIComponent(id)}`, { method: 'DELETE', headers: mutationHeaders(), cache: 'no-store' });
}
