import { z } from 'zod';

import { requestJson } from './request';

const instanceInfoSchema = z.object({
  name: z.string().min(1),
  allow_public_registration: z.boolean(),
  default_repository_visibility: z.enum(['public', 'private']),
});

export type InstanceInfo = z.infer<typeof instanceInfoSchema>;

export const fetchInstanceInfo = async (): Promise<InstanceInfo> =>
  instanceInfoSchema.parse(
    await requestJson('/api/v1/instance', {
      cache: 'no-store',
      errorLabel: 'Instance directory API',
    }),
  );
