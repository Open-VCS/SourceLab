import type { BranchTip, RepositoryBranch } from '$lib/api/lore';

export const branchViews = ['overview', 'active', 'stale', 'all'] as const;
export type BranchView = (typeof branchViews)[number];
export const overviewSize = 5;
export const detailBatchSize = 16;
const staleAge = 90 * 24 * 60 * 60 * 1000;

export function newBranchPullHref(repositoryHref: string, source: string, target: string): string {
  return `${repositoryHref}/pulls/new?${new URLSearchParams({ source, target })}`;
}

export function branchName(branch: RepositoryBranch): string {
  return branch.category ? `${branch.category}/${branch.name}` : branch.name;
}

export function branchActivity(branch: RepositoryBranch, tip?: BranchTip): number {
  const created = Date.parse(branch.created_at ?? '');
  const committed = Date.parse(tip?.committed_at ?? '');
  return Math.max(Number.isFinite(created) ? created : 0, Number.isFinite(committed) ? committed : 0);
}

export function branchAge(branch: RepositoryBranch, tip: BranchTip | undefined, defaultId: string, now: number) {
  if (branch.id === defaultId || branchActivity(branch, tip) >= now - staleAge) return 'active';
  return Number.isFinite(Date.parse(tip?.committed_at ?? '')) ? 'stale' : 'unknown';
}

export function filterBranches(branches: RepositoryBranch[], query: string) {
  const needle = query.trim().toLocaleLowerCase();
  return branches.filter((branch) => branchName(branch).toLocaleLowerCase().includes(needle));
}
