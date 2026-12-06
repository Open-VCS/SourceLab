import { cleanup, fireEvent, render, within } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';

const repositoryId = '550e8400-e29b-41d4-a716-446655440001';
const issueId = '550e8400-e29b-41d4-a716-446655440000';
const commentId = '550e8400-e29b-41d4-a716-446655440010';

const repository = {
  id: repositoryId,
  project_id: '550e8400-e29b-41d4-a716-446655440002',
  owner: 'alice',
  slug: 'demo-repository',
  description: 'A demo repository',
  visibility: 'public',
  archived: false,
  issues_enabled: true,
  pulls_enabled: true,
  provisioning_state: 'active',
  lore_remote_name: 'demo-repository',
  lore_remote_url: null,
  created_at: '2026-01-01T00:00:00Z',
};

const openIssue = {
  id: issueId,
  repository_id: repositoryId,
  title: 'Test issue',
  body: 'The **issue** body',
  state: 'open',
  author_id: '550e8400-e29b-41d4-a716-446655440003',
  created_at: '2026-07-27T10:00:00Z',
  updated_at: '2026-07-27T12:00:00Z',
};

const closedIssue = { ...openIssue, state: 'closed' };

const comment = {
  id: commentId,
  issue_id: issueId,
  body: 'A comment body',
  created_at: '2026-07-27T11:00:00Z',
};

const page = (items: Array<typeof openIssue>) => ({
  items,
  total: items.length,
  page: 1,
  per_page: 20,
  total_pages: 1,
});

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

const gotoMock = vi.fn();
const fetchRepositoryMock = vi.fn();
const listIssuesMock = vi.fn();
const getIssueMock = vi.fn();
const listCommentsMock = vi.fn();
const createIssueMock = vi.fn();
const createCommentMock = vi.fn();
const closeIssueMock = vi.fn();
const updateIssueMock = vi.fn();
let mocksInstalled = false;
type AuthMode = 'authenticated' | 'anonymous';
let authMode: AuthMode = 'authenticated';

const installMocks = (): void => {
  if (mocksInstalled) return;
  vi.doMock('$app/navigation', () => ({ goto: gotoMock }));
  vi.doMock('$app/state', () => ({
    page: {
      params: {
        username: 'alice',
        reponame: 'demo-repository',
        issue_id: issueId,
      },
      url: new URL('http://localhost/alice/demo-repository/issues'),
    },
  }));
  vi.doMock('$lib/auth.svelte', () => ({
    authState: {
      get status() {
        return authMode;
      },
      get isAuthenticated() {
        return authMode === 'authenticated';
      },
      get user() {
        return authMode === 'authenticated' ? { username: 'alice' } : null;
      },
    },
    initialiseAuth: vi.fn(),
  }));
  vi.doMock('$lib/api/repos', () => ({
    fetchRepositoryByOwnerAndSlug: fetchRepositoryMock,
  }));
  vi.doMock('$lib/api/issues', () => ({
    listRepositoryIssues: listIssuesMock,
    getRepositoryIssue: getIssueMock,
    listIssueComments: listCommentsMock,
    createRepositoryIssue: createIssueMock,
    createIssueComment: createCommentMock,
    closeRepositoryIssue: closeIssueMock,
    updateRepositoryIssue: updateIssueMock,
  }));
  mocksInstalled = true;
};

const renderListPage = async (
  overrides: Partial<typeof repository> = {},
  mode: AuthMode = 'authenticated',
) => {
  installMocks();
  authMode = mode;
  fetchRepositoryMock.mockResolvedValue({ ...repository, ...overrides });
  listIssuesMock.mockResolvedValue(page([openIssue]));
  const { default: IssuesPage } = await import(
    '../src/routes/[username]/[reponame]/issues/+page.svelte'
  );
  return render(IssuesPage);
};

const pageComments = (items: Array<typeof comment>) => ({
  items,
  total: items.length,
  page: 1,
  per_page: 100,
  total_pages: 1,
});

const renderDetailPage = async (
  issue = openIssue,
  mode: AuthMode = 'authenticated',
) => {
  installMocks();
  authMode = mode;
  fetchRepositoryMock.mockResolvedValue(repository);
  getIssueMock.mockResolvedValue(issue);
  listCommentsMock.mockResolvedValue(pageComments([comment]));
  const { default: IssuePage } = await import(
    '../src/routes/[username]/[reponame]/issues/[issue_id]/+page.svelte'
  );
  return render(IssuePage);
};

describe('issues list page', () => {
  it('lists public issues for anonymous visitors and offers sign-in instead of the compose form', async () => {
    const view = await renderListPage({}, 'anonymous');

    expect(await view.findByRole('link', { name: 'Test issue' })).toBeTruthy();
    expect(view.queryByRole('button', { name: 'Create issue' })).toBeNull();
    expect(view.queryByLabelText('Title')).toBeNull();
    expect(
      view.getByRole('link', { name: 'Sign in' }).getAttribute('href'),
    ).toBe('/sign-in');
    expect(gotoMock).not.toHaveBeenCalled();

    const nav = view.getByRole('navigation', {
      name: 'Repository navigation',
    });
    expect(within(nav).queryByRole('link', { name: 'Settings' })).toBeNull();
  });

  it('loads repository issues using the resolved repository id', async () => {
    const view = await renderListPage();

    expect(await view.findByRole('link', { name: 'Test issue' })).toBeTruthy();
    expect(fetchRepositoryMock).toHaveBeenCalledWith(
      'alice',
      'demo-repository',
    );
    expect(listIssuesMock).toHaveBeenCalledWith(repositoryId, {
      state: 'open',
    });
  });

  it('reloads issues when the state filter changes', async () => {
    const view = await renderListPage();
    await view.findByRole('link', { name: 'Test issue' });
    listIssuesMock.mockResolvedValue(page([closedIssue]));

    await fireEvent.click(view.getByRole('button', { name: 'Closed' }));

    await vi.waitFor(() =>
      expect(listIssuesMock).toHaveBeenLastCalledWith(repositoryId, {
        state: 'closed',
      }),
    );
  });

  it('creates an issue from the compose form', async () => {
    const view = await renderListPage();
    await view.findByRole('link', { name: 'Test issue' });
    createIssueMock.mockResolvedValue(openIssue);

    await fireEvent.input(view.getByLabelText('Title'), {
      target: { value: 'New bug' },
    });
    await fireEvent.input(view.getByLabelText('Description'), {
      target: { value: 'Something broke' },
    });
    await fireEvent.click(view.getByRole('button', { name: 'Create issue' }));

    await vi.waitFor(() =>
      expect(createIssueMock).toHaveBeenCalledWith(repositoryId, {
        title: 'New bug',
        body: 'Something broke',
      }),
    );
  });

  it('shows a notice instead of the form when issues are disabled', async () => {
    const view = await renderListPage({ issues_enabled: false });

    expect(await view.findByText('Issues are disabled')).toBeTruthy();
    expect(view.queryByRole('button', { name: 'Create issue' })).toBeNull();
    expect(listIssuesMock).not.toHaveBeenCalled();
  });
});

describe('issue detail page', () => {
  it('renders a public issue for anonymous visitors without comment or state controls', async () => {
    const view = await renderDetailPage(openIssue, 'anonymous');

    expect(
      await view.findByRole('heading', { name: 'Test issue' }),
    ).toBeTruthy();
    expect(view.getByText('A comment body')).toBeTruthy();
    expect(view.queryByRole('button', { name: 'Close issue' })).toBeNull();
    expect(view.queryByRole('button', { name: 'Comment' })).toBeNull();
    expect(view.queryByLabelText('Add a comment')).toBeNull();
    expect(
      view
        .getByRole('link', { name: 'Sign in to update this issue' })
        .getAttribute('href'),
    ).toBe('/sign-in');
    expect(
      view.getByRole('link', { name: 'Sign in' }).getAttribute('href'),
    ).toBe('/sign-in');
    expect(gotoMock).not.toHaveBeenCalled();
  });

  it('renders the issue body and comments', async () => {
    const view = await renderDetailPage();

    expect(
      await view.findByRole('heading', { name: 'Test issue' }),
    ).toBeTruthy();
    expect(view.getByText('A comment body')).toBeTruthy();
    expect(getIssueMock).toHaveBeenCalledWith(repositoryId, issueId);
    expect(listCommentsMock).toHaveBeenCalledWith(issueId, { perPage: 100 });
  });

  it('adds a comment and appends it to the thread', async () => {
    const view = await renderDetailPage();
    await view.findByRole('heading', { name: 'Test issue' });
    const newComment = {
      ...comment,
      id: '550e8400-e29b-41d4-a716-446655440011',
      body: 'New comment',
    };
    createCommentMock.mockResolvedValue(newComment);

    await fireEvent.input(view.getByLabelText('Add a comment'), {
      target: { value: 'New comment' },
    });
    await fireEvent.click(view.getByRole('button', { name: 'Comment' }));

    await vi.waitFor(() =>
      expect(createCommentMock).toHaveBeenCalledWith(issueId, {
        body: 'New comment',
      }),
    );
    expect(await view.findByText('New comment')).toBeTruthy();
  });

  it('closes an open issue', async () => {
    const view = await renderDetailPage();
    await view.findByRole('heading', { name: 'Test issue' });
    closeIssueMock.mockResolvedValue(closedIssue);

    await fireEvent.click(view.getByRole('button', { name: 'Close issue' }));

    await vi.waitFor(() =>
      expect(closeIssueMock).toHaveBeenCalledWith(repositoryId, issueId),
    );
  });

  it('reopens a closed issue through the update endpoint', async () => {
    const view = await renderDetailPage(closedIssue);
    await view.findByRole('heading', { name: 'Test issue' });
    updateIssueMock.mockResolvedValue(openIssue);

    await fireEvent.click(view.getByRole('button', { name: 'Reopen issue' }));

    await vi.waitFor(() =>
      expect(updateIssueMock).toHaveBeenCalledWith(repositoryId, issueId, {
        title: 'Test issue',
        body: 'The **issue** body',
        state: 'open',
      }),
    );
  });
});
