import { cleanup, fireEvent, render, waitFor } from '@testing-library/svelte';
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

type Issue = {
  id: string;
  repository_id: string;
  title: string;
  body: string;
  state: string;
  author_id: string;
  created_at: string;
  updated_at: string;
};

const repository = (provisioningState = 'active'): Repository => ({
  id: '00000000-0000-4000-8000-000000000001',
  slug: 'demo-repository',
  owner: 'alice',
  visibility: 'public',
  provisioning_state: provisioningState,
  lore_remote_name: 'demo-repository',
  lore_remote_url: null,
  created_at: '2026-01-01T00:00:00Z',
});

const issue = (id: string, title: string, state: string): Issue => ({
  id,
  repository_id: '00000000-0000-4000-8000-000000000001',
  title,
  body: `${title} body`,
  state,
  author_id: '00000000-0000-4000-8000-000000000002',
  created_at: '2026-07-20T12:00:00Z',
  updated_at: '2026-07-20T12:00:00Z',
});

const fetchRepositoryMock = vi.fn();
const fetchRepositoryIssuesMock = vi.fn();
const goto = vi.fn();

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
  vi.doUnmock('$app/navigation');
  vi.doUnmock('$app/state');
  vi.doUnmock('$lib/api/repos');
  vi.doUnmock('$lib/api/issues');
  vi.doUnmock('$lib/auth.svelte');
});

const loadPage = async () => {
  vi.doMock('$app/navigation', () => ({ goto }));
  vi.doMock('$app/state', () => ({
    page: { params: { username: 'alice', reponame: 'demo-repository' } },
  }));
  vi.doMock('$lib/auth.svelte', () => ({
    authState: { status: 'authenticated', isAuthenticated: true },
    initialiseAuth: vi.fn(),
  }));
  vi.doMock('$lib/api/repos', () => ({
    fetchRepositoryByOwnerAndSlug: fetchRepositoryMock,
  }));
  vi.doMock('$lib/api/issues', () => ({
    fetchRepositoryIssues: fetchRepositoryIssuesMock,
  }));

  const { default: IssuesPage } = await import(
    '../src/routes/[username]/[reponame]/issues/+page.svelte'
  );
  return render(IssuesPage);
};

describe('repository issues page', () => {
  it('renders repository issues and filters them by state', async () => {
    fetchRepositoryMock.mockResolvedValue(repository());
    fetchRepositoryIssuesMock.mockResolvedValue({
      items: [
        issue('1', 'Open issue', 'open'),
        issue('2', 'Closed issue', 'closed'),
      ],
      total: 2,
      page: 1,
      per_page: 30,
      total_pages: 1,
    });

    const view = await loadPage();

    expect(await view.findByRole('heading', { name: 'Open issue' })).toBeTruthy();
    expect(view.getByRole('heading', { name: 'Closed issue' })).toBeTruthy();
    expect(
      view.container
        .querySelector('.issues-summary')
        ?.textContent?.replace(/\s+/g, ' ')
        .trim(),
    ).toBe('1 open · 2 total');
    expect(
      view.getByRole('link', { name: 'alice' }).getAttribute('href'),
    ).toBe('/explore?owner=alice');

    const filter = view.getByLabelText('Filter by state');
    await fireEvent.change(filter, { target: { value: 'open' } });
    await waitFor(() =>
      expect(view.queryByRole('heading', { name: 'Closed issue' })).toBeNull(),
    );
    expect(view.getByRole('heading', { name: 'Open issue' })).toBeTruthy();

    await fireEvent.change(filter, { target: { value: 'closed' } });
    await waitFor(() =>
      expect(view.queryByRole('heading', { name: 'Open issue' })).toBeNull(),
    );
    expect(view.getByRole('heading', { name: 'Closed issue' })).toBeTruthy();
  });

  it('shows an empty state when a repository has no issues', async () => {
    fetchRepositoryMock.mockResolvedValue(repository());
    fetchRepositoryIssuesMock.mockResolvedValue({
      items: [],
      total: 0,
      page: 1,
      per_page: 30,
      total_pages: 0,
    });

    const view = await loadPage();

    expect(
      await view.findByText('No issues have been opened in this repository.'),
    ).toBeTruthy();
  });

  it('shows an error when issues cannot be loaded', async () => {
    fetchRepositoryMock.mockResolvedValue(repository());
    fetchRepositoryIssuesMock.mockRejectedValue(new Error('Issue API offline'));

    const view = await loadPage();

    expect((await view.findByRole('alert')).textContent).toContain(
      'Issue API offline',
    );
  });
});
