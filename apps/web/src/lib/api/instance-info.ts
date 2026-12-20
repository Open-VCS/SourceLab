import { catalogSchema, motion } from './themes';
import { z } from 'zod';

import { requestJson } from './request';

const instanceInfoSchema = z.object({
  color_scheme: z.enum(['light', 'dark', 'system']).optional(),
  themes: catalogSchema.optional(),
  motion: z.object({ level: motion, override: z.boolean() }).optional(),
  landing_mode: z
    .enum([
      'sign_in',
      'product_showcase',
      'explore_repositories',
      'custom_markdown',
    ])
    .optional(),
  landing_markdown: z.string().optional(),
  name: z.string().min(1),
  minimum_password_length: z.int().min(8).max(128).default(12),
  read_only: z.boolean().optional(),
  web_policy_required: z.boolean().optional(),
  web_policy_published: z.boolean().optional(),
  icon_url: z
    .string()
    .regex(/^\/api\/v1\/instance\/icon\?v=[a-f0-9]{64}$/)
    .optional(),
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
