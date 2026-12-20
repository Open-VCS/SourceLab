import { z } from 'zod';

import { mutationHeaders } from './csrf';
import { requestErrorWithStatus, requestJson } from './request';

const configurationValueSchema = z.union([
  z.string(),
  z.boolean(),
  z.int(),
  z.array(z.string()),
]);

export type ConfigurationValue = z.infer<typeof configurationValueSchema>;

const configurationSettingSchema = z
  .object({
    key: z.string().min(1),
    section: z.string().min(1),
    label: z.string().min(1),
    description: z.string().min(1),
    type: z.enum(['string', 'boolean', 'integer', 'list']),
    value: configurationValueSchema.optional(),
    running_value: configurationValueSchema.optional(),
    default: configurationValueSchema.optional(),
    constraints: z.string().optional(),
    choices: z.array(z.string().min(1)).optional(),
    source: z.enum(['default', 'toml', 'environment']),
    environment: z.string().optional(),
    editable: z.boolean(),
    read_only_reason: z.string().min(1).optional(),
    sensitive: z.boolean(),
    restart_required: z.boolean(),
    restart_pending: z.boolean(),
  })
  .refine(
    (setting) =>
      !setting.sensitive ||
      (setting.value === undefined &&
        setting.running_value === undefined &&
        setting.default === undefined &&
        !setting.editable),
    { message: 'Sensitive configuration must be redacted' },
  );

export const instanceConfigurationSchema = z.object({
  revision: z.string().min(1),
  settings: z.array(configurationSettingSchema),
  warnings: z.array(z.string()).optional(),
});

export type ConfigurationSetting = z.infer<typeof configurationSettingSchema>;
export type InstanceConfiguration = z.infer<typeof instanceConfigurationSchema>;

const configurationPath = '/api/v1/admin/configuration';

export const fetchInstanceConfiguration =
  async (signal?: AbortSignal): Promise<InstanceConfiguration> =>
    instanceConfigurationSchema.parse(
      await requestJson(configurationPath, {
        cache: 'no-store',
        signal,
        createError: requestErrorWithStatus,
        errorLabel: 'Instance configuration API',
      }),
    );

export const updateInstanceConfiguration = async (
  revision: string,
  changes: Record<string, ConfigurationValue>,
  signal?: AbortSignal,
): Promise<InstanceConfiguration> =>
  instanceConfigurationSchema.parse(
    await requestJson(configurationPath, {
      method: 'PATCH',
      signal,
      createError: requestErrorWithStatus,
      headers: mutationHeaders(),
      body: JSON.stringify({ revision, changes }),
      errorLabel: 'Instance configuration API',
    }),
  );
