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

export class ConfigurationHistoryAccessError extends Error {}

export type ConfigurationHistory = z.infer<typeof configurationHistorySchema>;

export type HistoryFilters = { outcome: string; from: string; through: string; setting_key: string };

export async function fetchConfigurationHistory(
  filters: HistoryFilters,
  before?: string,
): Promise<ConfigurationHistory> {
  const params = new URLSearchParams();
  for (const [key, value] of Object.entries(filters)) {
    if (value) params.set(key, value);
  }
  if (before) params.set('before', before);
  const query = params.size ? `?${params}` : '';
  return configurationHistorySchema.parse(
    await requestJson(`/api/v1/admin/configuration/history${query}`, {
      cache: 'no-store',
      errorLabel: 'Configuration history API',
      createError: (message, _code, status) =>
        status === 401 || status === 403
          ? new ConfigurationHistoryAccessError(message)
          : new Error(message),
    }),
  );
}
