import type { z } from 'zod';
import { mutationHeaders } from './csrf';
import { requestJson } from './request';

type Choice = 'inherit' | 'paused';

export function teamPausePolicyClient<T extends { default: Choice }>(segment: 'issue-intake' | 'mirroring-policy' | 'deletion-policy', schema: z.ZodType<T>) {
  const path = (id: string) => `/api/v1/teams/${encodeURIComponent(id)}/${segment}`;
  return {
    read: async (id: string): Promise<T> => schema.parse(await requestJson(path(id), { cache: 'no-store' })),
    save: async (id: string, value: Choice): Promise<T> => schema.parse(await requestJson(path(id), {
      method: 'PUT', headers: mutationHeaders(), body: JSON.stringify({ policy: value }),
    })),
  };
}
