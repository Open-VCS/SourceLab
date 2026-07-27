import { describe, expect, it } from 'vitest';
import {
  changelogEntries,
  issues,
  pullRequests,
  repositories,
} from '../src/lib/dashboard/placeholder';

// ---------------------------------------------------------------------------
// Repository data contract
// ---------------------------------------------------------------------------

describe('repositories', () => {
  it('contains at least one entry', () => {
    expect(repositories.length).toBeGreaterThan(0);
  });

  it('every entry satisfies the Repository shape', () => {
    for (const repo of repositories) {
      expect(typeof repo.name).toBe('string');
      expect(typeof repo.description).toBe('string');
      expect(typeof repo.updated).toBe('string');
      expect(['Private', 'Public']).toContain(repo.visibility);
    }
  });

});
// ---------------------------------------------------------------------------
// PullRequest data contract
// ---------------------------------------------------------------------------

describe('pullRequests', () => {
  it('contains at least one entry', () => {
    expect(pullRequests.length).toBeGreaterThan(0);
  });

  it('every entry satisfies the PullRequest shape', () => {
    for (const pr of pullRequests) {
      expect(typeof pr.title).toBe('string');
      expect(typeof pr.repository).toBe('string');
      expect(['Review requested', 'Draft']).toContain(pr.status);
      expect(typeof pr.comments).toBe('number');
      expect(typeof pr.updated).toBe('string');
    }
  });

});
// ---------------------------------------------------------------------------
// Issue data contract
// ---------------------------------------------------------------------------

describe('issues', () => {
  it('contains at least one entry', () => {
    expect(issues.length).toBeGreaterThan(0);
  });

  it('every entry satisfies the Issue shape', () => {
    for (const issue of issues) {
      expect(typeof issue.title).toBe('string');
      expect(typeof issue.repository).toBe('string');
      expect(['Open', 'In progress']).toContain(issue.status);
      expect(typeof issue.comments).toBe('number');
      expect(typeof issue.updated).toBe('string');
    }
  });

});
// ---------------------------------------------------------------------------
// ChangelogEntry data contract
// ---------------------------------------------------------------------------

describe('changelogEntries', () => {
  it('contains at least one entry', () => {
    expect(changelogEntries.length).toBeGreaterThan(0);
  });

  it('every entry satisfies the ChangelogEntry shape', () => {
    for (const entry of changelogEntries) {
      expect(typeof entry.date).toBe('string');
      expect(typeof entry.title).toBe('string');
      expect(typeof entry.summary).toBe('string');
    }
  });

});