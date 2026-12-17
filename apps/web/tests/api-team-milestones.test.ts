import { afterEach, expect, it, vi } from 'vitest';
import {
  createTeamMilestone,
  listMilestoneIssues,
  listTeamMilestones,
} from '../src/lib/api/team-milestones';

const team = '550e8400-e29b-41d4-a716-446655440000';
const id = '550e8400-e29b-41d4-a716-446655440001';
function reply(data: unknown) {
  const fetch = vi.fn().mockResolvedValue(Response.json(data));
  vi.stubGlobal('fetch', fetch);
  return fetch;
}
afterEach(() => vi.unstubAllGlobals());
it('keeps Team milestone search query literal and page-scoped', async () => {
  const fetch = reply({ items: [], can_manage: true, has_more: false });
  await listMilestoneIssues(team, id, 2, 'A&B');
  expect(fetch).toHaveBeenCalledWith(
    `/api/v1/teams/${team}/milestones/${id}/issues?page=2&q=A%26B`,
    expect.objectContaining({ cache: 'no-store' }),
  );
});
it('rejects invalid visible totals', async () => {
  reply({
    items: [
      { id, title: 'one', revision: 1, state: 'open', closed: 0, total: -1 },
    ],
    can_manage: true,
    has_more: false,
  });
  await expect(listTeamMilestones(team, 1)).rejects.toThrow();
});
it('does not report success if the mutation response has no milestone id', async () => {
  reply({ id: 'not-an-id' });
  await expect(createTeamMilestone(team, 'Studio')).rejects.toThrow();
});
