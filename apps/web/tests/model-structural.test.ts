import { describe, expect, it } from 'vitest';
import type {
  FilterOptions,
  LatestRevision,
  Repository,
  RepositoryCounts,
  RepositorySortField,
  SortOptions,
  SortOrder,
  TreeEntry,
} from '../src/lib/repositories/model';

// ---------------------------------------------------------------------------
// TreeEntry — name, path, type('file'|'directory'), size
// ---------------------------------------------------------------------------

describe('TreeEntry', () => {
  it('accepts a file entry shape', () => {
    const entry: TreeEntry = {
      name: 'README.md',
      path: '/README.md',
      type: 'file',
      size: 1024,
    };

    expect(entry.name).toBe('README.md');
    expect(entry.path).toBe('/README.md');
    expect(entry.type).toBe('file');
    expect(entry.size).toBe(1024);
  });

  it('accepts a directory entry shape', () => {
    const entry: TreeEntry = {
      name: 'src',
      path: '/src',
      type: 'directory',
      size: 0,
    };

    expect(entry.type).toBe('directory');
  });

  it('size is a number', () => {
    const entry: TreeEntry = {
      name: 'f',
      path: '/f',
      type: 'file',
      size: 0,
    };

    expect(typeof entry.size).toBe('number');
  });
});

// ---------------------------------------------------------------------------
// LatestRevision — id, shortId, message, author, committedAt
// ---------------------------------------------------------------------------

describe('LatestRevision', () => {
  it('accepts a valid shape', () => {
    const rev: LatestRevision = {
      id: 'abc123def4567890',
      shortId: 'abc123d',
      message: 'Initial commit',
      author: 'jordon',
      committedAt: '2026-07-27T12:00:00Z',
    };

    expect(rev.id).toBe('abc123def4567890');
    expect(rev.shortId).toBe('abc123d');
    expect(rev.message).toBe('Initial commit');
    expect(rev.author).toBe('jordon');
    expect(rev.committedAt).toBe('2026-07-27T12:00:00Z');
  });

  it('all fields are strings', () => {
    const rev: LatestRevision = {
      id: 'a',
      shortId: 'b',
      message: 'c',
      author: 'd',
      committedAt: 'e',
    };

    expect(typeof rev.id).toBe('string');
    expect(typeof rev.shortId).toBe('string');
    expect(typeof rev.message).toBe('string');
    expect(typeof rev.author).toBe('string');
    expect(typeof rev.committedAt).toBe('string');
  });
});

// ---------------------------------------------------------------------------
// RepositoryCounts — stars, forks, openIssues (all numbers)
// ---------------------------------------------------------------------------

describe('RepositoryCounts', () => {
  it('accepts a valid shape', () => {
    const counts: RepositoryCounts = {
      stars: 42,
      forks: 7,
      openIssues: 3,
    };

    expect(counts.stars).toBe(42);
    expect(counts.forks).toBe(7);
    expect(counts.openIssues).toBe(3);
  });

  it('all fields are numbers', () => {
    const counts: RepositoryCounts = {
      stars: 0,
      forks: 0,
      openIssues: 0,
    };

    expect(typeof counts.stars).toBe('number');
    expect(typeof counts.forks).toBe('number');
    expect(typeof counts.openIssues).toBe('number');
  });

  it('accepts zero values', () => {
    const counts: RepositoryCounts = {
      stars: 0,
      forks: 0,
      openIssues: 0,
    };

    expect(counts.stars).toBe(0);
    expect(counts.forks).toBe(0);
    expect(counts.openIssues).toBe(0);
  });
});

// ---------------------------------------------------------------------------
// Repository — full shape with nested objects
// ---------------------------------------------------------------------------

describe('Repository', () => {
  it('accepts a complete shape with all fields populated', () => {
    const counts: RepositoryCounts = {
      stars: 100,
      forks: 25,
      openIssues: 5,
    };
    const revision: LatestRevision = {
      id: 'fullhash',
      shortId: 'short',
      message: 'Add feature',
      author: 'dev',
      committedAt: '2026-07-01T00:00:00Z',
    };
    const treeEntry: TreeEntry = {
      name: 'src',
      path: '/src',
      type: 'directory',
      size: 0,
    };
    const repo: Repository = {
      owner: 'versionlab',
      name: 'versionlab',
      description: 'The VersionLab platform',
      visibility: 'public',
      language: 'TypeScript',
      license: 'MIT',
      topics: ['versionlab', 'forgejo'],
      counts,
      defaultBranch: 'main',
      latestRevision: revision,
      treeEntries: [treeEntry],
      readme: '# VersionLab',
      updatedAt: '2026-07-27T12:00:00Z',
      routeTarget: '/versionlab/versionlab',
    };

    expect(repo.owner).toBe('versionlab');
    expect(repo.name).toBe('versionlab');
    expect(repo.description).toBe('The VersionLab platform');
    expect(repo.visibility).toBe('public');
    expect(repo.language).toBe('TypeScript');
    expect(repo.license).toBe('MIT');
    expect(repo.topics).toEqual(['versionlab', 'forgejo']);
    expect(repo.counts).toBe(counts);
    expect(repo.defaultBranch).toBe('main');
    expect(repo.latestRevision).toBe(revision);
    expect(repo.treeEntries).toEqual([treeEntry]);
    expect(repo.readme).toBe('# VersionLab');
    expect(repo.updatedAt).toBe('2026-07-27T12:00:00Z');
    expect(repo.routeTarget).toBe('/versionlab/versionlab');
  });

  it('allows nullable fields to be null', () => {
    const counts: RepositoryCounts = {
      stars: 0,
      forks: 0,
      openIssues: 0,
    };
    const revision: LatestRevision = {
      id: 'a',
      shortId: 'b',
      message: 'c',
      author: 'd',
      committedAt: 'e',
    };
    const repo: Repository = {
      owner: 'o',
      name: 'n',
      description: 'd',
      visibility: 'private',
      language: null,
      license: null,
      topics: [],
      counts,
      defaultBranch: 'main',
      latestRevision: revision,
      treeEntries: [],
      readme: null,
      updatedAt: '2026-01-01T00:00:00Z',
      routeTarget: null,
    };

    expect(repo.language).toBeNull();
    expect(repo.license).toBeNull();
    expect(repo.readme).toBeNull();
    expect(repo.routeTarget).toBeNull();
  });

  it('accepts an empty treeEntries array', () => {
    const counts: RepositoryCounts = {
      stars: 0,
      forks: 0,
      openIssues: 0,
    };
    const revision: LatestRevision = {
      id: 'a',
      shortId: 'b',
      message: 'c',
      author: 'd',
      committedAt: 'e',
    };
    const repo: Repository = {
      owner: 'o',
      name: 'n',
      description: 'd',
      visibility: 'public',
      language: null,
      license: null,
      topics: [],
      counts,
      defaultBranch: 'main',
      latestRevision: revision,
      treeEntries: [],
      readme: null,
      updatedAt: '2026-01-01T00:00:00Z',
      routeTarget: null,
    };

    expect(repo.treeEntries).toEqual([]);
  });

  it('readme can be a long string', () => {
    const counts: RepositoryCounts = {
      stars: 0,
      forks: 0,
      openIssues: 0,
    };
    const revision: LatestRevision = {
      id: 'a',
      shortId: 'b',
      message: 'c',
      author: 'd',
      committedAt: 'e',
    };
    const repo: Repository = {
      owner: 'o',
      name: 'n',
      description: 'd',
      visibility: 'public',
      language: 'Rust',
      license: 'Apache-2.0',
      topics: [],
      counts,
      defaultBranch: 'main',
      latestRevision: revision,
      treeEntries: [],
      readme: '# Title\n\nLong content here.',
      updatedAt: '2026-01-01T00:00:00Z',
      routeTarget: '/o/n',
    };

    expect(repo.readme).toContain('Long content');
  });
});

// ---------------------------------------------------------------------------
// RepositorySortField — 'name' | 'updated'
// ---------------------------------------------------------------------------

describe('RepositorySortField', () => {
  it('accepts "name"', () => {
    const field: RepositorySortField = 'name';

    expect(field).toBe('name');
  });

  it('accepts "updated"', () => {
    const field: RepositorySortField = 'updated';

    expect(field).toBe('updated');
  });
});

// ---------------------------------------------------------------------------
// SortOrder — 'asc' | 'desc'
// ---------------------------------------------------------------------------

describe('SortOrder', () => {
  it('accepts "asc"', () => {
    const order: SortOrder = 'asc';

    expect(order).toBe('asc');
  });

  it('accepts "desc"', () => {
    const order: SortOrder = 'desc';

    expect(order).toBe('desc');
  });
});

// ---------------------------------------------------------------------------
// SortOptions — field and order
// ---------------------------------------------------------------------------

describe('SortOptions', () => {
  it('accepts name ascending', () => {
    const opts: SortOptions = { field: 'name', order: 'asc' };

    expect(opts.field).toBe('name');
    expect(opts.order).toBe('asc');
  });

  it('accepts updated descending', () => {
    const opts: SortOptions = { field: 'updated', order: 'desc' };

    expect(opts.field).toBe('updated');
    expect(opts.order).toBe('desc');
  });

  it('all fields are the correct types', () => {
    const opts: SortOptions = { field: 'name', order: 'asc' };

    expect(typeof opts.field).toBe('string');
    expect(typeof opts.order).toBe('string');
  });
});

// ---------------------------------------------------------------------------
// FilterOptions — optional visibility and language
// ---------------------------------------------------------------------------

describe('FilterOptions', () => {
  it('accepts an empty shape (no filters)', () => {
    const opts: FilterOptions = {};

    expect(opts.visibility).toBeUndefined();
    expect(opts.language).toBeUndefined();
  });

  it('accepts only visibility', () => {
    const opts: FilterOptions = { visibility: 'public' };

    expect(opts.visibility).toBe('public');
    expect(opts.language).toBeUndefined();
  });

  it('accepts only language', () => {
    const opts: FilterOptions = { language: 'Rust' };

    expect(opts.language).toBe('Rust');
    expect(opts.visibility).toBeUndefined();
  });

  it('accepts both fields set', () => {
    const opts: FilterOptions = {
      visibility: 'private',
      language: 'TypeScript',
    };

    expect(opts.visibility).toBe('private');
    expect(opts.language).toBe('TypeScript');
  });

  it('visibility discriminates public from private', () => {
    const pub: FilterOptions = { visibility: 'public' };
    const priv: FilterOptions = { visibility: 'private' };

    expect(pub.visibility).toBe('public');
    expect(priv.visibility).toBe('private');
  });
});
