// ---------------------------------------------------------------------------
// Repository domain model — strict readonly types for trusted local data.
// No Zod; these are compile-time guarantees only.
// ---------------------------------------------------------------------------

/** A single entry in the repository tree. */
export interface TreeEntry {
  readonly name: string;
  readonly path: string;
  readonly type: 'file' | 'directory';
  readonly size: number;
}

/** The latest revision (commit) on the default branch. */
export interface LatestRevision {
  readonly id: string;
  readonly shortId: string;
  readonly message: string;
  readonly author: string;
  readonly committedAt: string;
}

/** Aggregate counts surfaced in the sidebar. */
export interface RepositoryCounts {
  readonly stars: number;
  readonly forks: number;
  readonly openIssues: number;
}

/** A showcase repository entry. */
export interface Repository {
  readonly owner: string;
  readonly name: string;
  readonly description: string;
  readonly visibility: 'public' | 'private';
  readonly language: string | null;
  readonly license: string | null;
  readonly topics: readonly string[];
  readonly counts: RepositoryCounts;
  readonly defaultBranch: string;
  readonly latestRevision: LatestRevision;
  readonly treeEntries: readonly TreeEntry[];
  readonly readme: string | null;
  readonly updatedAt: string;
  /** Route target path (e.g. `/versionlab/versionlab`). `null` = unavailable. */
  readonly routeTarget: string | null;
}

/** Sort field selector. */
export type RepositorySortField = 'name' | 'updated';

/** Sort order. */
export type SortOrder = 'asc' | 'desc';

/** Options for `sortRepositories`. */
export interface SortOptions {
  readonly field: RepositorySortField;
  readonly order: SortOrder;
}

/** Filter options for `filterRepositories`. */
export interface FilterOptions {
  readonly visibility?: 'public' | 'private';
  readonly language?: string;
}
