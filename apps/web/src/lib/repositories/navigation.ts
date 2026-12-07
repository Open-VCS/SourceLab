// ---------------------------------------------------------------------------
// Repository navigation contract — the repository-specific pages share one
// tab set, so the active section is derived from the resolved route pathname
// instead of being hard-coded by each page.
// ---------------------------------------------------------------------------

export const repositorySections = [
  'code',
  'issues',
  'pulls',
  'branches',
  'commits',
  'compare',
  'settings',
] as const;

export type RepositorySection = (typeof repositorySections)[number];

const sectionFromSegment = (segment: string | undefined): RepositorySection => {
  switch (segment) {
    case 'issues':
      return 'issues';
    case 'pulls':
      return 'pulls';
    case 'branches':
      return 'branches';
    case 'commits':
      return 'commits';
    case 'compare':
      return 'compare';
    case 'settings':
      return 'settings';
    default:
      return 'code';
  }
};

/**
 * Resolve the active repository tab from a pathname such as
 * `/alice/demo-repository/issues/42`. Unknown or deeper repository paths fall
 * back to the code section, which owns the repository root route.
 */
export const repositorySectionFromPath = (
  pathname: string,
): RepositorySection => {
  const segments = pathname.split('/').filter((segment) => segment.length > 0);
  return sectionFromSegment(segments[2]);
};
