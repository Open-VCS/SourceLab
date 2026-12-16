import { z } from 'zod';
import { readJsonWithDeadline } from './read-deadline';
import { requestErrorWithStatus } from './request';

const count = z.int().nonnegative();
const sampleSchema = z.object({
  sampled_at: z.iso.datetime(),
  users: count,
  repositories: count,
  access_groups: count,
});
const trendSchema = z.object({
  samples: z.array(sampleSchema).max(365),
  retention_days: z.int().min(1).max(365),
  observed_at: z.iso.datetime().optional(),
});

export type UsageTrendPoint = z.infer<typeof sampleSchema>;
export type UsageTrend = z.infer<typeof trendSchema>;

export async function fetchUsageTrend(abort: AbortSignal): Promise<UsageTrend> {
  return trendSchema.parse(await readJsonWithDeadline('/api/v1/admin/usage-trends', {
    signal: abort, errorLabel: 'Usage trends API',
    createError: requestErrorWithStatus,
  }, 'SourceLab did not respond to the usage trends request.'));
}
