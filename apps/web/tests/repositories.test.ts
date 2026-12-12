import { describe, expect, it } from 'vitest';
import {
  landingPreviewFixture,
  showcaseRepositories,
} from '../src/lib/repositories/showcase';
import {
  filterRepositories,
  searchRepositories,
  sortRepositories,
} from '../src/lib/repositories/query';

// ---------------------------------------------------------------------------
// Showcase data contract
// ---------------------------------------------------------------------------

describe('showcase data', () => {
  it('provides a disclosed static landing preview fixture without live claims', () => {
    expect(landingPreviewFixture.disclosure).toContain('static');
    expect(landingPreviewFixture.routeTarget).toBeNull();
    expect(landingPreviewFixture.entries.length).toBeGreaterThan(0);
    expect(landingPreviewFixture.details.every((detail) => detail.value !== '')).toBe(true);
  });
  it('contains a versionlab/versionlab entry with a route target', () => {
    const repo = showcaseRepositories.find(
      (r) => r.owner === 'versionlab' && r.name === 'versionlab',
    );

    expect(repo).toBeDefined();
    expect(repo?.routeTarget).toBe('/versionlab/versionlab');
  });

  it('marks at least one repository as unavailable (routeTarget null)', () => {
    const unavailable = showcaseRepositories.filter(
      (r) => r.routeTarget === null,
    );

    expect(unavailable.length).toBeGreaterThanOrEqual(1);
  });

  it('only versionlab/versionlab has a non-null route target', () => {
    const routeTargets = showcaseRepositories
      .filter((r) => r.routeTarget !== null)
      .map((r) => r.routeTarget);

    expect(routeTargets).toEqual(['/versionlab/versionlab']);
  });

  it('every entry satisfies the Repository shape', () => {
    for (const repo of showcaseRepositories) {
      expect(typeof repo.owner).toBe('string');
      expect(typeof repo.name).toBe('string');
      expect(typeof repo.description).toBe('string');
      expect(['public', 'private']).toContain(repo.visibility);
      expect(typeof repo.updatedAt).toBe('string');
      expect(Array.isArray(repo.topics)).toBe(true);
    }
  });

  it('returns a readonly array reference', () => {
    // The exported array itself should not be mutable by callers
    expect(Object.isFrozen(showcaseRepositories)).toBe(true);
  });
});

// ---------------------------------------------------------------------------
// Model immutability (compile-time structural checks via runtime probes)
// ---------------------------------------------------------------------------

describe('Repository model immutability', () => {
  it('repository objects have readonly properties', () => {
    const repo = showcaseRepositories.find(
      (r) => r.owner === 'versionlab' && r.name === 'versionlab',
    );
    expect(repo).toBeDefined();
    if (repo === undefined) return;
    expect(Object.isFrozen(repo)).toBe(true);
  });

  it('topics array is frozen', () => {
    const repo = showcaseRepositories.find(
      (r) => r.owner === 'versionlab' && r.name === 'versionlab',
    );
    expect(repo).toBeDefined();
    if (repo === undefined) return;
    expect(Object.isFrozen(repo.topics)).toBe(true);
  });
});

// ---------------------------------------------------------------------------
// searchRepositories — case-insensitive across owner, name, description, topics
// ---------------------------------------------------------------------------

describe('searchRepositories', () => {
  it('matches by owner (case-insensitive)', () => {
    const results = searchRepositories(showcaseRepositories, 'VersionLab');

    expect(results.length).toBeGreaterThanOrEqual(1);
    expect(
      results.every(
        (r) =>
          r.owner.toLowerCase().includes('versionlab') ||
          r.name.toLowerCase().includes('versionlab') ||
          r.description.toLowerCase().includes('versionlab') ||
          r.topics.some((t) => t.toLowerCase().includes('versionlab')),
      ),
    ).toBe(true);
  });

  it('matches by repository name', () => {
    const results = searchRepositories(showcaseRepositories, 'versionlab');

    expect(results.length).toBeGreaterThanOrEqual(1);
  });

  it('matches by description content', () => {
    // Pick a word that appears in exactly one repo's description
    const uniqueWord = 'forgejo';
    const results = searchRepositories(showcaseRepositories, uniqueWord);

    expect(results.length).toBeGreaterThanOrEqual(1);
    expect(
      results.every(
        (r) =>
          r.description.toLowerCase().includes(uniqueWord.toLowerCase()) ||
          r.name.toLowerCase().includes(uniqueWord.toLowerCase()) ||
          r.owner.toLowerCase().includes(uniqueWord.toLowerCase()) ||
          r.topics.some((t) => t.toLowerCase().includes(uniqueWord.toLowerCase())),
      ),
    ).toBe(true);
  });

  it('matches by topic', () => {
    // Find a topic that exists in the showcase data
    const topicRepo = showcaseRepositories.find((r) => r.topics.length > 0);
    if (topicRepo === undefined) return;

    const topic = topicRepo.topics[0];
    expect(topic).toBeDefined();
    if (topic === undefined) return;

    const results = searchRepositories(showcaseRepositories, topic);
    expect(results.length).toBeGreaterThanOrEqual(1);
  });

  it('returns empty for a term that matches nothing', () => {
    const results = searchRepositories(
      showcaseRepositories,
      'zzz_no_match_99999',
    );

    expect(results).toEqual([]);
  });

  it('is case-insensitive for all search axes', () => {
    const lower = searchRepositories(showcaseRepositories, 'versionlab');
    const upper = searchRepositories(showcaseRepositories, 'VERSIONLAB');
    const mixed = searchRepositories(showcaseRepositories, 'VersionLab');

    expect(lower.length).toBe(upper.length);
    expect(lower.length).toBe(mixed.length);
  });

  it('does not mutate the source array', () => {
    const frozen = [...showcaseRepositories];
    const before = frozen.length;

    searchRepositories(frozen, 'test');

    expect(frozen.length).toBe(before);
  });

  it('returns all repositories when query is empty', () => {
    const results = searchRepositories(showcaseRepositories, '');
    expect(results.length).toBe(showcaseRepositories.length);
  });
});

// ---------------------------------------------------------------------------
// filterRepositories — combined visibility / language
// ---------------------------------------------------------------------------

describe('filterRepositories', () => {
  it('filters by public visibility', () => {
    const results = filterRepositories(showcaseRepositories, {
      visibility: 'public',
    });

    expect(results.length).toBeGreaterThanOrEqual(1);
    expect(results.every((r) => r.visibility === 'public')).toBe(true);
  });

  it('filters by private visibility', () => {
    const results = filterRepositories(showcaseRepositories, {
      visibility: 'private',
    });

    expect(results.every((r) => r.visibility === 'private')).toBe(true);
  });

  it('filters by language', () => {
    const results = filterRepositories(showcaseRepositories, {
      language: 'Rust',
    });

    expect(results.every((r) => r.language === 'Rust')).toBe(true);
  });

  it('combines visibility and language filters', () => {
    const results = filterRepositories(showcaseRepositories, {
      visibility: 'public',
      language: 'TypeScript',
    });

    expect(
      results.every(
        (r) => r.visibility === 'public' && r.language === 'TypeScript',
      ),
    ).toBe(true);
  });

  it('returns all when no filters are provided', () => {
    const results = filterRepositories(showcaseRepositories, {});

    expect(results.length).toBe(showcaseRepositories.length);
  });

  it('returns empty when filter matches nothing', () => {
    const results = filterRepositories(showcaseRepositories, {
      visibility: 'private',
      language: 'COBOL',
    });

    expect(results).toEqual([]);
  });

  it('does not mutate the source array', () => {
    const frozen = [...showcaseRepositories];
    const before = frozen.length;

    filterRepositories(frozen, { visibility: 'public' });

    expect(frozen.length).toBe(before);
  });
});

// ---------------------------------------------------------------------------
// sortRepositories — deterministic updated / name sorting
// ---------------------------------------------------------------------------

describe('sortRepositories', () => {
  it('sorts by name ascending by default', () => {
    const results = sortRepositories(showcaseRepositories);

    const names = results.map((r) => r.name);
    const sorted = [...names].sort((a, b) => a.localeCompare(b));

    expect(names).toEqual(sorted);
  });

  it('sorts by name descending', () => {
    const results = sortRepositories(showcaseRepositories, {
      field: 'name',
      order: 'desc',
    });

    const names = results.map((r) => r.name);
    const sorted = [...names].sort((a, b) => b.localeCompare(a));

    expect(names).toEqual(sorted);
  });

  it('sorts by updatedAt descending (newest first) by default when field is updated', () => {
    const results = sortRepositories(showcaseRepositories, {
      field: 'updated',
    });

    const dates = results.map((r) => r.updatedAt);
    const sorted = [...dates].sort((a, b) => b.localeCompare(a));

    expect(dates).toEqual(sorted);
  });

  it('sorts by updatedAt ascending', () => {
    const results = sortRepositories(showcaseRepositories, {
      field: 'updated',
      order: 'asc',
    });

    const dates = results.map((r) => r.updatedAt);
    const sorted = [...dates].sort((a, b) => a.localeCompare(b));

    expect(dates).toEqual(sorted);
  });

  it('does not mutate the source array', () => {
    const frozen = [...showcaseRepositories];
    const before = frozen.length;

    sortRepositories(frozen, { field: 'name', order: 'asc' });

    expect(frozen.length).toBe(before);
  });

  it('returns a new array reference', () => {
    const results = sortRepositories(showcaseRepositories);

    expect(results).not.toBe(showcaseRepositories);
  });
});
