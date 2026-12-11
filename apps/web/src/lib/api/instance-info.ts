import { z } from 'zod';

import { requestJson } from './request';

const instanceInfoSchema = z.object({
  name: z.string().min(1),
  icon_url: z.string().regex(/^\/api\/v1\/instance\/icon\?v=[a-f0-9]{64}$/).optional(),
  allow_public_registration: z.boolean(),
  allow_invitation_registration: z.boolean().default(false),
  allow_user_public_visibility: z.boolean().default(true),
  allow_user_repository_creation: z.boolean().default(true),
  allow_user_team_creation: z.boolean().default(true),
  allow_user_access_group_creation: z.boolean().default(true),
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
