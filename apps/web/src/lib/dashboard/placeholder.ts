export type Repository = {
  readonly name: string;
  readonly description: string;
  readonly updated: string;
  readonly visibility: 'Private' | 'Public';
};

export type PullRequest = {
  readonly title: string;
  readonly repository: string;
  readonly status: 'Review requested' | 'Draft';
  readonly comments: number;
  readonly updated: string;
};

export type Issue = {
  readonly title: string;
  readonly repository: string;
  readonly status: 'Open' | 'In progress';
  readonly comments: number;
  readonly updated: string;
};

export type ChangelogEntry = {
  readonly date: string;
  readonly title: string;
  readonly summary: string;
};

export const repositories: readonly Repository[] = [
  {
    name: 'source-lab',
    description: 'The SourceLab forge application',
    updated: 'Updated 2h ago',
    visibility: 'Private',
  },
  {
    name: 'lore-adapters',
    description: 'Typed adapters for Lore repositories',
    updated: 'Updated yesterday',
    visibility: 'Public',
  },
  {
    name: 'field-notes',
    description: 'Working notes for the next release',
    updated: 'Updated 4d ago',
    visibility: 'Private',
  },
  {
    name: 'design-contract',
    description: 'SourceLab interface and interaction rules',
    updated: 'Updated 1w ago',
    visibility: 'Public',
  },
];

export const pullRequests: readonly PullRequest[] = [
  {
    title: 'Make repository context easier to scan',
    repository: 'source-lab',
    status: 'Review requested',
    comments: 6,
    updated: 'updated 2 hours ago',
  },
  {
    title: 'Add portable repository metadata reader',
    repository: 'lore-adapters',
    status: 'Draft',
    comments: 2,
    updated: 'updated yesterday',
  },
];

export const issues: readonly Issue[] = [
  {
    title: 'Document self-managed database setup',
    repository: 'source-lab',
    status: 'Open',
    comments: 4,
    updated: 'updated 3 hours ago',
  },
  {
    title: 'Clarify repository visibility labels',
    repository: 'design-contract',
    status: 'In progress',
    comments: 1,
    updated: 'updated 2 days ago',
  },
];

export const changelogEntries: readonly ChangelogEntry[] = [
  {
    date: 'JUL 18',
    title: 'A clearer forge shell',
    summary: 'Repository identity and navigation now stay close at hand.',
  },
  {
    date: 'JUL 11',
    title: 'Portable by default',
    summary: 'The database layer keeps SQLite, Postgres, and MySQL in step.',
  },
  {
    date: 'JUL 03',
    title: 'Context in the record',
    summary: 'Documentation and repository structure share one readable surface.',
  },
];
