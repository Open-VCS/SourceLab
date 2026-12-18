import { afterEach, describe, expect, it, vi } from 'vitest';
import { listRepositoryReports } from '$lib/api/repository-reports';

afterEach(() => vi.unstubAllGlobals());

const decision = {
  id: 'd6d161e9-30f9-46e4-9857-2c8ae1f8c6dc',
  category: 'abuse',
  reason: 'Review this target.',
  status: 'resolved',
  created_at: '2026-01-01T00:00:00Z',
  resolved_at: '2026-01-02T00:00:00Z',
};
function respondWith(items: unknown[]) {
  vi.stubGlobal('fetch', async () => Response.json({ items, next_after: null }));
}

describe('moderation queue API contract', () => {
  it('accepts a mixed page including the server’s absent profile key on repository reports', async () => {
    const repository = { ...decision, repository_id: '5b907b80-d720-46f1-92ac-14cfa7350d19', repository_path: 'team/project' };
    const profile = { ...decision, id: '044bd760-6587-4169-a04e-8d8ed160497e', profile_username: 'target', resolved_by_username: 'reviewer' };
    respondWith([repository, profile]);
    await expect(listRepositoryReports('resolved')).resolves.toEqual({ items: [repository, profile], next_after: null });
  });

  it('still rejects a report with neither a repository nor a profile target', async () => {
    respondWith([decision]);
    await expect(listRepositoryReports('resolved')).rejects.toThrow();
  });
});
