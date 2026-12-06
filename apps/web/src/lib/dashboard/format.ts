import type { Issue } from '$lib/api/issues';
import type { PullRequest } from '$lib/api/pulls';
import type { Repository } from '$lib/api/repos';

export type DashboardStats = {
  readonly repositories: number;
  readonly openIssues: number;
  readonly openPullRequests: number;
  readonly publicRepositories: number;
  readonly privateRepositories: number;
};

export const computeDashboardStats = (
  repositories: readonly Repository[],
  issues: readonly Issue[],
  pullRequests: readonly PullRequest[],
): DashboardStats => ({
  repositories: repositories.length,
  openIssues: issues.filter((issue) => isOpenState(issue.state)).length,
  openPullRequests: pullRequests.filter((pullRequest) => isOpenState(pullRequest.state)).length,
  publicRepositories: repositories.filter(
    (repository) => repository.visibility.toLowerCase() === 'public',
  ).length,
  privateRepositories: repositories.filter(
    (repository) => repository.visibility.toLowerCase() === 'private',
  ).length,
});

export const isOpenState = (state: string): boolean =>
  state.toLowerCase() === 'open';

/** Build a deep link to a repository using its canonical owner/slug path. */
export const repositoryPath = (repository: Repository): string =>
  `/${encodeURIComponent(repository.owner)}/${encodeURIComponent(repository.slug)}`;

/** Human label for a repository, used in activity rows and suggestions. */
export const repositoryLabel = (repository: Repository): string =>
  `${repository.owner}/${repository.slug}`;

/**
 * Resolve what a person typed into the dashboard jump field.
 *
 * Exact `owner/slug` and exact slug matches win before prefix matches so a
 * short slug never shadows an explicit owner path.
 */
export const findRepositoryByQuery = (
  repositories: readonly Repository[],
  query: string,
): Repository | null => {
  const normalized = query.trim().toLowerCase();
  if (normalized.length === 0) return null;

  return (
    repositories.find(
      (repository) => repositoryLabel(repository).toLowerCase() === normalized,
    ) ??
    repositories.find(
      (repository) => repository.slug.toLowerCase() === normalized,
    ) ??
    repositories.find((repository) =>
      repositoryLabel(repository).toLowerCase().startsWith(normalized),
    ) ??
    repositories.find((repository) =>
      repository.slug.toLowerCase().startsWith(normalized),
    ) ??
    null
  );
};

/** Case-insensitive repository filter shared by the sidebar and explore page. */
export const filterRepositories = (
  repositories: readonly Repository[],
  query: string,
): Repository[] => {
  const normalized = query.trim().toLowerCase();
  if (normalized.length === 0) return [...repositories];

  return repositories.filter((repository) => {
    const haystack = [
      repository.owner,
      repository.slug,
      repository.description,
      repository.visibility,
    ]
      .join(' ')
      .toLowerCase();
    return haystack.includes(normalized);
  });
};

const MINUTE = 60_000;
const HOUR = 60 * MINUTE;
const DAY = 24 * HOUR;

/**
 * Compact relative time for activity rows. Invalid or missing timestamps are
 * reported honestly instead of rendering an empty or invented date.
 */
export const formatRelativeTime = (
  timestamp: string,
  now: Date = new Date(),
): string => {
  const parsed = Date.parse(timestamp);
  if (Number.isNaN(parsed)) return 'Date unavailable';

  const elapsed = now.getTime() - parsed;
  if (elapsed < MINUTE) return 'just now';
  if (elapsed < HOUR) {
    const minutes = Math.floor(elapsed / MINUTE);
    return `${minutes} min ago`;
  }
  if (elapsed < DAY) {
    const hours = Math.floor(elapsed / HOUR);
    return `${hours} hr ago`;
  }

  const days = Math.floor(elapsed / DAY);
  if (days === 1) return 'yesterday';
  if (days < 7) return `${days} days ago`;
  if (days < 30) {
    const weeks = Math.floor(days / 7);
    return `${weeks} wk ago`;
  }
  if (days < 365) {
    const months = Math.floor(days / 30);
    return `${months} mo ago`;
  }

  const years = Math.floor(days / 365);
  return `${years} yr ago`;
};
