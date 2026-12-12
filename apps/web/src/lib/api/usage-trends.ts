import { z } from 'zod';
import { readWithDeadline } from './read-deadline';
import { requestJson } from './request';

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
});

export type UsageTrendPoint = z.infer<typeof sampleSchema>;
export type UsageTrend = z.infer<typeof trendSchema>;

export function fetchUsageTrend(abort: AbortSignal): Promise<UsageTrend> {
  return readWithDeadline(async (deadline) => trendSchema.parse(
    await requestJson('/api/v1/admin/usage-trends', {
      cache: 'no-store', signal: AbortSignal.any([abort, deadline]), errorLabel: 'Usage trends API',
    }),
  ), 'VersionLab did not respond to the usage trends request.');
}
