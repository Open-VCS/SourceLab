import { z } from 'zod';
import { requestJson } from './request';

const schema = z.object({ youtube: z.boolean(), figma: z.boolean() });
export type MarkdownEmbedPolicy = z.infer<typeof schema>;

export async function fetchMarkdownEmbedPolicy(signal: AbortSignal): Promise<MarkdownEmbedPolicy> {
  return schema.parse(await requestJson('/api/v1/markdown-embeds', { signal, cache: 'no-store' }));
}
