import { z } from 'zod';

import { mutationHeaders } from './csrf';
import { requestJson } from './request';

const pullSettingsSchema = z.object({
  pulls_enabled: z.boolean(),
  invalidate_approvals_on_source_refresh: z.boolean().default(true),
  minimum_approvals: z.number().int().min(0).max(20),
  required_check_contexts: z.array(z.string()).max(20).default([]),
  merge_message_template: z.string(),
});

export type PullSettings = z.infer<typeof pullSettingsSchema>;

const path = (repositoryId: string): string =>
  `/api/v1/repos/${encodeURIComponent(repositoryId)}/pull-settings`;

export const fetchPullSettings = async (
  repositoryId: string,
): Promise<PullSettings> =>
  pullSettingsSchema.parse(await requestJson(path(repositoryId)));

export const savePullSettings = async (
  repositoryId: string,
  updates: Partial<PullSettings>,
): Promise<PullSettings> =>
  pullSettingsSchema.parse(
    await requestJson(path(repositoryId), {
      method: 'PATCH',
      headers: mutationHeaders(),
      body: JSON.stringify(updates),
    }),
  );
