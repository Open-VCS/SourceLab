import { z } from 'zod';
import { readWithDeadline } from './read-deadline';
import { requestJson } from './request';

const count = z.int().nonnegative();
const teamSchema = z.object({
  id: z.string().min(1),
  name: z.string(),
  slug: z.string().min(1),
  active_member_count: count,
  active_owner_count: count,
  repository_count: count,
});
const directorySchema = z.object({
  items: z.array(teamSchema).max(25),
  next_after: z.string().min(1).nullable(),
});

export type DirectoryTeam = z.infer<typeof teamSchema>;

export function listAdminTeams(q: string, after: string | null, lifecycle: AbortSignal) {
  const query = new URLSearchParams();
  if (q) query.set('q', q);
  if (after) query.set('after', after);
  return readWithDeadline(async (signal) => directorySchema.parse(
    await requestJson(`/api/v1/admin/teams?${query}`, {
      cache: 'no-store',
      errorLabel: 'Team directory API',
      signal: AbortSignal.any([signal, lifecycle]),
    }),
  ), 'VersionLab did not respond to the Team directory request.');
}
