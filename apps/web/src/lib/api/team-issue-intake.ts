import { z } from 'zod';
import { teamPausePolicyClient } from './team-pause-policy';

const schema = z.object({
  policy: z.enum(['inherit', 'paused']),
  instance_intake: z.enum(['open', 'paused']),
  effective_intake: z.enum(['open', 'paused']),
}).transform(({ policy, ...view }) => ({ ...view, default: policy }));

export type TeamIssueIntake = z.infer<typeof schema>;

export const { read: getTeamIssueIntake, save: updateTeamIssueIntake } = teamPausePolicyClient('issue-intake', schema);
