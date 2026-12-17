import { z } from 'zod';
import { readJsonWithDeadline } from './read-deadline';
import { requestErrorWithStatus } from './request';

const schema = z.object({
  selected: z.boolean(),
  recording: z.boolean(),
  through: z.iso.date(),
  days: z.array(z.object({ date: z.iso.date(), reads: z.int().positive() })).max(14),
});

export type OverviewTraffic = z.infer<typeof schema>;

export async function fetchOverviewTraffic(id: string, signal: AbortSignal): Promise<OverviewTraffic> {
  return schema.parse(await readJsonWithDeadline(
    `/api/v1/repos/${encodeURIComponent(id)}/overview-traffic`,
    { signal, createError: requestErrorWithStatus, errorLabel: 'Repository overview traffic API' },
    'SourceLab did not respond to the overview traffic request.',
  ));
}
