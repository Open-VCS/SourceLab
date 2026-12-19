import { z } from 'zod';
import { teamPausePolicyClient } from './team-pause-policy';

const schema = z.object({
  applicable: z.boolean(),
  policy: z.enum(['inherit', 'paused']),
  instance_deletion: z.enum(['open', 'paused']),
  effective_deletion: z.enum(['open', 'paused']),
}).transform(({ policy, ...view }) => ({ ...view, default: policy }));

export type TeamDeletionPolicy = z.infer<typeof schema>;

export const { read: getTeamDeletionPolicy, save: updateTeamDeletionPolicy } = teamPausePolicyClient('deletion-policy', schema);
