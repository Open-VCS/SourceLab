import { cleanup, render } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';

type Repository = {
  id: string;
  slug: string;
  owner: string;
  visibility: string;
  provisioning_state: string;
  lore_remote_name: string;
  lore_remote_url: string | null;
  created_at: string;
};

const repository = (provisioningState: string): Repository => ({
  id: '00000000-0000-4000-8000-000000000001',
  slug: 'demo-repository',
  owner: 'alice',
  visibility: 'public',
  provisioning_state: provisioningState,
  lore_remote_name: 'demo-repository',
  lore_remote_url: 'https://lore.example/demo-repository',
  created_at: '2026-01-01T00:00:00Z',
});

const fetchRepositoryMock = vi.fn();
const fetchHistoryMock = vi.fn();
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
  auth: AuthSnapshot = { status: 'authenticated', isAuthenticated: true },
) => {
  currentAuthState = auth;
  vi.doMock('$app/navigation', () => ({ goto }));
  vi.doMock('$app/state', () => ({
    page: {
      params: { username: 'alice', reponame: 'demo-repository' },
      url: new URL('http://localhost/alice/demo-repository/commits'),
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
  vi.doMock('$lib/api/lore', () => ({ fetchHistory: fetchHistoryMock }));

  const { default: CommitsPage } = await import(
    '../src/routes/[username]/[reponame]/commits/+page.svelte'
  );
  return render(CommitsPage);
};

describe('commits page', () => {
  it('loads commits for anonymous visitors without redirecting', async () => {
    fetchRepositoryMock.mockResolvedValue(repository('active'));
    fetchHistoryMock.mockResolvedValue({
      entries: [{ revision: 'abcdef1234567890', summary: 'Public change' }],
      has_more: false,
      total: 1,
    });

    const view = await loadPage({
      status: 'anonymous',
      isAuthenticated: false,
    });

    expect(await view.findByText('Public change')).toBeTruthy();
    expect(goto).not.toHaveBeenCalled();
  });

  it('renders commit revisions and the total count', async () => {
    fetchRepositoryMock.mockResolvedValue(repository('active'));
    fetchHistoryMock.mockResolvedValue({
      entries: [
        { revision: 'abcdef1234567890', summary: 'First change' },
        { revision: '1234567890abcdef', summary: 'Second change' },
      ],
      has_more: false,
      total: 2,
    });

    const view = await loadPage();

    expect(await view.findByText('First change')).toBeTruthy();
    expect(view.getByText('Second change')).toBeTruthy();
    expect(view.getByText('abcdef12')).toBeTruthy();
    expect(
      view.getByRole('link', { name: 'abcdef12' }).getAttribute('href'),
    ).toBe('?revision=abcdef1234567890');
    expect(view.getByText('2 commits')).toBeTruthy();
    expect(view.getByRole('heading', { name: 'Commits' })).toBeTruthy();
    expect(fetchHistoryMock).toHaveBeenCalledWith(
      '00000000-0000-4000-8000-000000000001',
      200,
    );
  });

  it('notes when only cached revisions are shown', async () => {
    fetchRepositoryMock.mockResolvedValue(repository('active'));
    fetchHistoryMock.mockResolvedValue({
      entries: [{ revision: 'abcdef1234567890', summary: 'Latest' }],
      has_more: true,
      total: 5,
    });

    const view = await loadPage();

    expect(await view.findByText('Latest')).toBeTruthy();
    expect(
      view.getByText('Showing the latest 1 cached revisions.'),
    ).toBeTruthy();
  });

  it('shows the provisioning message instead of commits', async () => {
    fetchRepositoryMock.mockResolvedValue(repository('pending'));

    const view = await loadPage();

    expect(
      await view.findByText(
        'Repository content is unavailable until provisioning is active.',
      ),
    ).toBeTruthy();
    expect(fetchHistoryMock).not.toHaveBeenCalled();
  });

  it('shows an error when the repository cannot be loaded', async () => {
    fetchRepositoryMock.mockRejectedValue(new Error('Repository unavailable'));

    const view = await loadPage();

    expect((await view.findByRole('alert')).textContent).toContain(
      'Repository unavailable',
    );
  });
});
