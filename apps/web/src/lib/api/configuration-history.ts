import { z } from 'zod';

import { requestJson } from './request';

const cursorSchema = z.string().regex(/^[1-9]\d*$/);

const configurationHistorySchema = z.object({
  entries: z.array(
    z.object({
      id: cursorSchema,
      actor_id: z.string().min(1),
      actor_username: z.string().min(1).optional(),
      source: z.enum(['configuration_api', 'compatibility_api']),
      outcome: z.enum(['saved', 'pending', 'unconfirmed']),
      setting_keys: z.array(z.string().min(1)).min(1),
      occurred_at: z.iso.datetime({ offset: true }),
    }),
  ),
  next_before: cursorSchema.optional(),
});

export type ConfigurationHistory = z.infer<typeof configurationHistorySchema>;

export async function fetchConfigurationHistory(
  before?: string,
): Promise<ConfigurationHistory> {
  const query = before ? `?${new URLSearchParams({ before })}` : '';
  return configurationHistorySchema.parse(
    await requestJson(`/api/v1/admin/configuration/history${query}`, {
      cache: 'no-store',
      errorLabel: 'Configuration history API',
    }),
  );
}
