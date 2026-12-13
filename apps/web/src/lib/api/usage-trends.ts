import { z } from 'zod';
import { readJsonWithDeadline } from './read-deadline';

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

export class UsageTrendHTTPError extends Error {
  constructor(message: string, readonly status: number) { super(message); }
}

export async function fetchUsageTrend(abort: AbortSignal): Promise<UsageTrend> {
  return trendSchema.parse(await readJsonWithDeadline('/api/v1/admin/usage-trends', {
    signal: abort, errorLabel: 'Usage trends API',
    createError: (message, _code, status) => new UsageTrendHTTPError(message, status),
  }, 'SourceLab did not respond to the usage trends request.'));
}
