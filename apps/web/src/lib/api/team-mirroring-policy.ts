import { z } from 'zod';
import { teamPausePolicyClient } from './team-pause-policy';

const schema = z.object({
  policy: z.enum(['inherit', 'paused']),
  instance_mirroring: z.enum(['open', 'paused']),
  effective_mirroring: z.enum(['open', 'paused']),
}).transform(({ policy, ...view }) => ({ ...view, default: policy }));

export type TeamMirroringPolicy = z.infer<typeof schema>;

export const { read: getTeamMirroringPolicy, save: updateTeamMirroringPolicy } = teamPausePolicyClient('mirroring-policy', schema);
