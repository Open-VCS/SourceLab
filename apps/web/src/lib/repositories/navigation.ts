// ---------------------------------------------------------------------------
// Repository navigation contract — the repository-specific pages share one
// tab set, so the active section is derived from the resolved route pathname
// instead of being hard-coded by each page.
// ---------------------------------------------------------------------------

export const repositorySections = [
  'code',
  'issues',
  'milestones',
  'pulls',
  'branches',
  'commits',
  'compare',
  'pipelines',
  'wiki',
  'settings',
  'usage',
  'activity',
] as const;

export type RepositorySection = (typeof repositorySections)[number];

export const repositorySectionLabels: Record<RepositorySection, string> = {
  code: 'Code',
  issues: 'Issues',
  milestones: 'Milestones',
  pulls: 'Pull requests',
  branches: 'Branches',
  commits: 'Commits',
  compare: 'Compare',
  pipelines: 'Pipelines',
  wiki: 'Wiki',
  settings: 'Settings',
  usage: 'Usage',
  activity: 'Activity',
};

const sectionFromSegment = (segment: string | undefined): RepositorySection => {
  switch (segment) {
    case 'issues':
      return 'issues';
    case 'milestones':
      return 'milestones';
    case 'pulls':
      return 'pulls';
    case 'branches':
      return 'branches';
    case 'commits':
      return 'commits';
    case 'compare':
      return 'compare';
    case 'pipelines':
      return 'pipelines';
    case 'wiki':
      return 'wiki';
    case 'settings':
      return 'settings';
    case 'usage':
      return 'usage';
    case 'activity':
      return 'activity';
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
  view?: string | null,
): RepositorySection => {
  const segments = pathname.split('/').filter((segment) => segment.length > 0);
  if (segments.length === 2 && view === 'pulls') return 'pulls';
  return sectionFromSegment(segments[2]);
};

export const repositorySettingsPages = [
  { slug: '', label: 'General' },
  { slug: 'repository', label: 'Repository' },
  { slug: 'custom-properties', label: 'Custom properties' },
  { slug: 'access', label: 'Collaborators' },
  { slug: 'access-tokens', label: 'Access tokens' },
  { slug: 'revision-status', label: 'Revision status' },
  { slug: 'runners', label: 'Runners' },
  { slug: 'deployment-targets', label: 'Deployment targets' },
  { slug: 'variables', label: 'CI/CD variables' },
  { slug: 'mirrors', label: 'Mirrors' },
  { slug: 'webhooks', label: 'Webhooks' },
  { slug: 'pulls', label: 'Pull request rules' },
  { slug: 'labels', label: 'Labels' },
  { slug: 'label-bots', label: 'Label bots' },
  { slug: 'issue-fields', label: 'Issue fields' },
] as const;

export type RepositorySettingsSlug = (typeof repositorySettingsPages)[number]['slug'];

export const repositorySettingsPageFromPath = (pathname: string) => {
  const segments = pathname.split('/').filter(Boolean);
  if (segments[2] !== 'settings') return undefined;
  return repositorySettingsPages.find(({ slug }) => slug === (segments[3] ?? ''));
};
