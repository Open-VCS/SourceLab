import { z } from 'zod';
import { requestJson } from './request';

const comparisonVersion = z.object({
  number: z.number().int().positive(),
  base_revision: z.string().regex(/^[0-9a-f]{64}$/i),
  head_revision: z.string().regex(/^[0-9a-f]{64}$/i),
  reason: z.enum(['opened', 'baseline', 'source_updated', 'mirror_updated']),
  recorded_at: z.string(),
});
const pageSchema = z.object({
  versions: z.array(comparisonVersion),
  next_before: z.number().int().positive().optional(),
});

export type PullComparisonVersion = z.infer<typeof comparisonVersion>;

export async function fetchPullComparisonVersions(pull: string, before?: number) {
  const query = before === undefined ? '' : `?before=${before}`;
  return pageSchema.parse(await requestJson(
    `/api/v1/user/work/pulls/${encodeURIComponent(pull)}/comparison-versions${query}`,
    { cache: 'no-store', errorLabel: 'Pull request comparison history' },
  ));
}
