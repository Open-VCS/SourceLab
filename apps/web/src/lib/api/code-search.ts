import { z } from 'zod';
import { mutationHeaders } from './csrf';
import { requestJson } from './request';

const state = z.object({
  stage: z.enum(['missing', 'building', 'ready', 'failed']),
  revision: z.string(),
  folder: z.string().default(''),
  coverage: z.object({ indexed: z.number(), source_bytes: z.number(), excluded: z.number(), limited: z.number() }),
});
const results = state.extend({
  items: z.array(z.object({ path: z.string(), line: z.number().int().positive(), text: z.string() })),
  truncated: z.boolean(),
});
export type CodeSearchState = z.infer<typeof state>;
export type CodeSearchResults = z.infer<typeof results>;
export type CodeSearchPin = { branch_id: string; revision: string; folder?: string };

const endpoint = (id: string) => `/api/v1/repos/${encodeURIComponent(id)}/code-search`;

export async function buildCodeSearch(id: string, pin: CodeSearchPin) {
  return state.parse(await requestJson(`${endpoint(id)}/build`, {
    method: 'POST', headers: mutationHeaders(), body: JSON.stringify(pin),
  }));
}
export async function codeSearchStatus(id: string, pin: CodeSearchPin) {
  return state.parse(await requestJson(`${endpoint(id)}?${new URLSearchParams(pin)}`, { cache: 'no-store' }));
}
export async function searchCode(id: string, pin: CodeSearchPin, q: string) {
  return results.parse(await requestJson(`${endpoint(id)}?${new URLSearchParams({ ...pin, q })}`, { cache: 'no-store' }));
}
