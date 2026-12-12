import type { Repository } from './model';

export interface LandingPreviewFixture {
  readonly disclosure: string;
  readonly owner: string;
  readonly name: string;
  readonly description: string;
  readonly defaultBranch: string;
  readonly revision: string;
  readonly entries: readonly {
    readonly name: string;
    readonly type: 'file' | 'directory';
    readonly summary: string;
  }[];
  readonly readme: readonly string[];
  readonly details: readonly { readonly label: string; readonly value: string }[];
  readonly routeTarget: null;
}

const landingPreviewEntries = [
  { name: 'chapters', type: 'directory', summary: 'Directory' },
  { name: 'lore.toml', type: 'file', summary: 'Repository manifest' },
  { name: 'notes', type: 'directory', summary: 'Directory' },
  { name: 'README.md', type: 'file', summary: 'Documentation' },
] satisfies LandingPreviewFixture['entries'];

export const landingPreviewFixture: LandingPreviewFixture = Object.freeze({
  disclosure: 'Illustrative static preview. Repository data and actions are unavailable.',
  owner: 'sample',
  name: 'field-notes',
  description: 'A small Lore repository for notes, chapters, and working context.',
  defaultBranch: 'main',
  revision: 'preview-001',
  entries: Object.freeze(landingPreviewEntries),
  readme: Object.freeze([
    'Field notes for a Lore collection.',
    'Start with the chapters, then follow the links in the record.',
  ]),
  details: Object.freeze([
    { label: 'Repository model', value: 'Lore-first' },
    { label: 'Deployment direction', value: 'Hosted or self-managed' },
    { label: 'Preview state', value: 'Static and illustrative' },
  ]),
  routeTarget: null,
});

// ---------------------------------------------------------------------------
// Centralized showcase repository data — the single source of visible repos.
// Every entry is `as const` and the exported array is Object.frozen so callers
// cannot mutate shared state.
// ---------------------------------------------------------------------------

const entries = [
  {
    owner: 'versionlab',
    name: 'versionlab',
    description:
      'VersionLab is a hosted and self-managed web platform for creating, hosting, browsing, and collaborating on Lore repositories.',
    visibility: 'public',
    language: 'Rust',
    license: 'MIT',
    topics: ['lore', 'hosted', 'forgejo', 'collaboration'],
    counts: { stars: 128, forks: 24, openIssues: 7 },
    defaultBranch: 'main',
    latestRevision: {
      id: 'a1b2c3d4e5f6a1b2c3d4e5f6a1b2c3d4e5f6a1b2',
      shortId: 'a1b2c3d',
      message: 'Implement repository showcase module',
      author: 'versionlab-bot',
      committedAt: '2026-07-21T10:00:00Z',
    },
    treeEntries: [
      { name: 'Cargo.toml', path: 'Cargo.toml', type: 'file', size: 1024 },
      { name: 'README.md', path: 'README.md', type: 'file', size: 4096 },
      {
        name: 'crates',
        path: 'crates',
        type: 'directory',
        size: 0,
      },
    ],
    readme: '# VersionLab\n\nA platform for Lore repositories.',
    updatedAt: '2026-07-21T10:00:00Z',
    routeTarget: '/versionlab/versionlab',
  },
  {
    owner: 'versionlab',
    name: 'website',
    description: 'VersionLab marketing website and documentation.',
    visibility: 'public',
    language: 'TypeScript',
    license: 'MIT',
    topics: ['website', 'documentation', 'svelte'],
    counts: { stars: 32, forks: 5, openIssues: 2 },
    defaultBranch: 'main',
    latestRevision: {
      id: 'b2c3d4e5f6a1b2c3d4e5f6a1b2c3d4e5f6a1b2c3',
      shortId: 'b2c3d4e',
      message: 'Update landing page copy',
      author: 'docs-team',
      committedAt: '2026-07-20T15:30:00Z',
    },
    treeEntries: [
      { name: 'package.json', path: 'package.json', type: 'file', size: 512 },
      {
        name: 'src',
        path: 'src',
        type: 'directory',
        size: 0,
      },
    ],
    readme: '# VersionLab Website\n\nPublic-facing website.',
    updatedAt: '2026-07-20T15:30:00Z',
    routeTarget: null,
  },
  {
    owner: 'acme-corp',
    name: 'internal-tools',
    description: 'Internal development utilities and scripts.',
    visibility: 'private',
    language: 'TypeScript',
    license: null,
    topics: ['internal', 'tooling'],
    counts: { stars: 3, forks: 0, openIssues: 1 },
    defaultBranch: 'main',
    latestRevision: {
      id: 'c3d4e5f6a1b2c3d4e5f6a1b2c3d4e5f6a1b2c3d4',
      shortId: 'c3d4e5f',
      message: 'Add lint script',
      author: 'devops',
      committedAt: '2026-07-18T09:15:00Z',
    },
    treeEntries: [
      {
        name: 'scripts',
        path: 'scripts',
        type: 'directory',
        size: 0,
      },
    ],
    readme: null,
    updatedAt: '2026-07-18T09:15:00Z',
    routeTarget: null,
  },
  {
    owner: 'rust-lang',
    name: 'rust-analyzer',
    description: 'A Rust compiler front-end for IDEs — language server.',
    visibility: 'public',
    language: 'Rust',
    license: 'MIT OR Apache-2.0',
    topics: ['rust', 'lsp', 'ide', 'analyzer'],
    counts: { stars: 9400, forks: 1100, openIssues: 320 },
    defaultBranch: 'master',
    latestRevision: {
      id: 'd4e5f6a1b2c3d4e5f6a1b2c3d4e5f6a1b2c3d4e5',
      shortId: 'd4e5f6a',
      message: 'Fix hover over generic closure',
      author: 'matklad',
      committedAt: '2026-07-19T12:00:00Z',
    },
    treeEntries: [
      { name: 'Cargo.toml', path: 'Cargo.toml', type: 'file', size: 2048 },
      {
        name: 'crates',
        path: 'crates',
        type: 'directory',
        size: 0,
      },
    ],
    readme: '# rust-analyzer\n\nAn experimental Rust compiler front-end for IDEs.',
    updatedAt: '2026-07-19T12:00:00Z',
    routeTarget: null,
  },
  {
    owner: 'example-org',
    name: 'data-pipeline',
    description: 'ETL pipeline for ingesting and transforming analytics data.',
    visibility: 'public',
    language: 'Python',
    license: 'Apache-2.0',
    topics: ['data', 'etl', 'analytics', 'pipeline'],
    counts: { stars: 56, forks: 12, openIssues: 4 },
    defaultBranch: 'main',
    latestRevision: {
      id: 'e5f6a1b2c3d4e5f6a1b2c3d4e5f6a1b2c3d4e5f6',
      shortId: 'e5f6a1b',
      message: 'Add CSV transformer stage',
      author: 'data-eng',
      committedAt: '2026-07-17T08:45:00Z',
    },
    treeEntries: [
      { name: 'pyproject.toml', path: 'pyproject.toml', type: 'file', size: 768 },
      {
        name: 'src',
        path: 'src',
        type: 'directory',
        size: 0,
      },
    ],
    readme: '# Data Pipeline\n\nA Python ETL pipeline.',
    updatedAt: '2026-07-17T08:45:00Z',
    routeTarget: null,
  },
] as const satisfies readonly Repository[];

// Freeze the array and each element so runtime mutation is impossible.
export const showcaseRepositories: readonly Repository[] = Object.freeze(
  entries.map((r) => Object.freeze({ ...r, topics: Object.freeze([...r.topics]) }) as Repository),
);
