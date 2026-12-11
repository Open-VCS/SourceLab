import { z } from 'zod';
import { mutationHeaders } from './csrf';
import { requestJson } from './request';

const endpoint = '/api/v1/auth/terms';
const revision = z.string().regex(/^(?:[a-f0-9]{64})?$/);
const policySchema = z.object({
  required: z.boolean(), revision, markdown: z.string(), signed_in: z.boolean(), accepted: z.boolean(),
});
export type WebPolicy = z.infer<typeof policySchema>;

export async function readWebPolicy(statusOnly = false, signal?: AbortSignal): Promise<WebPolicy> {
  return policySchema.parse(await requestJson(statusOnly ? `${endpoint}?status=1` : endpoint, { cache: 'no-store', signal }));
}

export async function acceptWebPolicy(version: string): Promise<void> {
  await requestJson(endpoint, {
    method: 'POST', headers: mutationHeaders(), cache: 'no-store', body: JSON.stringify({ revision: version, accepted: true }),
  });
}
