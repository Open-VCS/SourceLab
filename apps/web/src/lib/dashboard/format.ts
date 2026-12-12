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
