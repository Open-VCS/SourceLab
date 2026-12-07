import { describe, expect, it } from 'vitest';
import type { RepositoryBranch } from '../src/lib/api/lore';
import { branchAge, branchName, filterBranches } from '../src/lib/repositories/branches';
import { repositorySectionFromPath } from '../src/lib/repositories/navigation';

const branch: RepositoryBranch = {
  id: 'feature',
  name: 'Camera',
  category: 'Feature',
  revision: 'a'.repeat(64),
  current: false,
  created_at: '2026-01-01T00:00:00Z',
};
const now = Date.parse('2026-12-07T00:00:00Z');

describe('repository branch catalog', () => {
  it('filters case-insensitively by qualified branch name', () => {
    expect(branchName(branch)).toBe('Feature/Camera');
    expect(filterBranches([branch], ' feature/cAM ')).toEqual([branch]);
    expect(filterBranches([branch], 'audio')).toEqual([]);
  });

  it('uses real activity and keeps the default branch active', () => {
    expect(branchAge(branch, undefined, 'feature', now)).toBe('active');
    expect(branchAge(branch, undefined, '', now)).toBe('unknown');
    expect(branchAge(branch, { summary: 'Initial', revision: branch.revision, committed_at: '2026-01-03T00:00:00Z' }, '', now)).toBe('stale');
    expect(branchAge(branch, { summary: 'Latest', revision: branch.revision, committed_at: '2026-11-13T00:00:00Z' }, '', now)).toBe('active');
    expect(branchAge({ ...branch, created_at: '2026-12-05T00:00:00Z' }, undefined, '', now)).toBe('active');
  });

  it('routes the dedicated Branches tab', () => {
    expect(repositorySectionFromPath('/river/rendering-engine/branches')).toBe('branches');
  });
});
