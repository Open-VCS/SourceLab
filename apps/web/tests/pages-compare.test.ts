import { cleanup, render } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';

const repository = {
  id: '00000000-0000-4000-8000-000000000001',
  slug: 'demo-repository',
  owner: 'alice',
  visibility: 'public',
  provisioning_state: 'active',
  lore_remote_name: 'demo-repository',
  lore_remote_url: 'https://lore.example/demo-repository',
  created_at: '2026-01-01T00:00:00Z',
};

const base = 'a'.repeat(64);
const head = 'b'.repeat(64);

const fetchRepositoryMock = vi.fn();
const fetchHistoryMock = vi.fn();
const fetchCompareMock = vi.fn();
const goto = vi.fn();
type AuthSnapshot = { status: string; isAuthenticated: boolean };
let currentAuthState: AuthSnapshot = {
  status: 'authenticated',
  isAuthenticated: true,
};

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
  vi.doUnmock('$app/navigation');
  vi.doUnmock('$app/state');
  vi.doUnmock('$lib/api/repos');
  vi.doUnmock('$lib/api/lore');
  vi.doUnmock('$lib/auth.svelte');
});

const loadPage = async (
  search = '',
  auth: AuthSnapshot = { status: 'authenticated', isAuthenticated: true },
) => {
  currentAuthState = auth;
  vi.doMock('$app/navigation', () => ({ goto }));
  vi.doMock('$app/state', () => ({
    page: {
      params: { username: 'alice', reponame: 'demo-repository' },
      url: new URL(`https://sourcelab.example/alice/demo-repository/compare${search}`),
    },
  }));
  vi.doMock('$lib/auth.svelte', () => ({
    authState: {
      get status() {
        return currentAuthState.status;
      },
      get isAuthenticated() {
        return currentAuthState.isAuthenticated;
      },
    },
    initialiseAuth: vi.fn(),
  }));
  vi.doMock('$lib/api/repos', () => ({
    fetchRepositoryByOwnerAndSlug: fetchRepositoryMock,
  }));
  vi.doMock('$lib/api/lore', () => ({
    fetchHistory: fetchHistoryMock,
    fetchCompare: fetchCompareMock,
  }));

  const { default: ComparePage } = await import(
    '../src/routes/[username]/[reponame]/compare/+page.svelte'
  );
  return render(ComparePage);
};

describe('compare page', () => {
  it('compares revisions for anonymous visitors without redirecting', async () => {
    fetchRepositoryMock.mockResolvedValue(repository);
    fetchHistoryMock.mockResolvedValue({
      entries: [
        { revision: head, summary: 'Newest change' },
        { revision: base, summary: 'Older change' },
      ],
      has_more: false,
      total: 2,
    });
    fetchCompareMock.mockResolvedValue({
      base,
      head,
      files: [],
      files_changed: 0,
      additions: 0,
      deletions: 0,
    });

    const view = await loadPage('', {
      status: 'anonymous',
      isAuthenticated: false,
    });

    expect(
      await view.findByText('No changes between these revisions.'),
    ).toBeTruthy();
    expect(fetchCompareMock).toHaveBeenCalledWith(repository.id, base, head);
    expect(goto).not.toHaveBeenCalled();
  });

  it('renders the file summary and patch lines', async () => {
    fetchRepositoryMock.mockResolvedValue(repository);
    fetchHistoryMock.mockResolvedValue({
      entries: [
        { revision: head, summary: 'Newest change' },
        { revision: base, summary: 'Older change' },
      ],
      has_more: false,
      total: 2,
    });
    fetchCompareMock.mockResolvedValue({
      base,
      head,
      files: [
        {
          path: 'src/main.go',
          action: 'keep',
          patch: '@@ -1 +1 @@\n-old line\n+new line\n',
          binary: false,
          additions: 1,
          deletions: 1,
        },
      ],
      files_changed: 1,
      additions: 1,
      deletions: 1,
    });

    const view = await loadPage();

    expect(await view.findByText('src/main.go')).toBeTruthy();
    expect(view.getByText('1 file changed')).toBeTruthy();
    expect(view.getByText('new line')).toBeTruthy();
    expect(view.getByText('old line')).toBeTruthy();
    expect(fetchCompareMock).toHaveBeenCalledWith(repository.id, base, head);
  });

  it('uses base and head from the query string when they are known revisions', async () => {
    fetchRepositoryMock.mockResolvedValue(repository);
    fetchHistoryMock.mockResolvedValue({
      entries: [
        { revision: head, summary: 'Newest change' },
        { revision: base, summary: 'Older change' },
      ],
      has_more: false,
      total: 2,
    });
    fetchCompareMock.mockResolvedValue({
      base,
      head,
      files: [],
      files_changed: 0,
      additions: 0,
      deletions: 0,
    });

    const view = await loadPage(`?base=${base}&head=${head}`);

    expect(await view.findByText('No changes between these revisions.')).toBeTruthy();
    expect(fetchCompareMock).toHaveBeenCalledWith(repository.id, base, head);
  });
});
