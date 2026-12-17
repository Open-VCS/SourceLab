import { cleanup, fireEvent, render, within } from '@testing-library/svelte';
import { SvelteURL } from 'svelte/reactivity';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { setIssueInstanceReadOnly } from './fixtures/issue-instance-policy';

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
  labels: [] as Array<{ id: string; name: string; color: string }>,
  assignees: [] as Array<{ id: string; username: string }>,
  milestone: null as { id: string; title: string; state: string } | null,
  comments_count: 0,
};

const closedIssue = { ...openIssue, state: 'closed' };

const comment = {
  id: commentId,
  issue_id: issueId,
  body: 'A comment body',
  created_at: '2026-07-27T11:00:00Z',
};

const labelId = '550e8400-e29b-41d4-a716-446655440020';
const milestoneId = '550e8400-e29b-41d4-a716-446655440021';
const assigneeId = '550e8400-e29b-41d4-a716-446655440022';

const repositoryLabel = {
  id: labelId,
  repository_id: repositoryId,
  name: 'bug',
  color: '#d73a4a',
  description: 'Something is broken',
  created_at: '2026-07-01T10:00:00Z',
};

const repositoryMilestone = {
  id: milestoneId,
  repository_id: repositoryId,
  title: 'v1.0',
  description: 'First release',
  due_date: null,
  state: 'open',
  created_at: '2026-07-01T10:00:00Z',
  closed_at: null,
};

const issueWithRelations = {
  ...openIssue,
  labels: [{ id: labelId, name: 'bug', color: '#d73a4a' }],
  assignees: [{ id: assigneeId, username: 'bob' }],
  milestone: { id: milestoneId, title: 'v1.0', state: 'open' },
  comments_count: 1,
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
  route.href = issuesURL;
  vi.clearAllMocks();
});

const issuesURL = 'http://localhost/alice/demo-repository/issues';
const route = new SvelteURL(issuesURL);
const gotoMock = vi.fn(async (href: string | URL) => {
  route.href = new URL(href, route).href;
});
const fetchRepositoryMock = vi.fn();
const listIssuesMock = vi.fn();
const getIssueMock = vi.fn();
const getIssueHierarchyMock = vi.fn();
const getIssueDependenciesMock = vi.fn();
const getIssueDuplicatesMock = vi.fn();
const listCommentsMock = vi.fn();
const createCommentMock = vi.fn();
const closeIssueMock = vi.fn();
const reopenIssueMock = vi.fn();
const fetchPermissionsMock = vi.fn();
const listRepositoryLabelsMock = vi.fn();
const listRepositoryMilestonesMock = vi.fn();
const searchAssigneeCandidatesMock = vi.fn();
const replaceIssueLabelsMock = vi.fn();
const recordViewedWorkMock = vi.fn();
const replaceIssueAssigneesMock = vi.fn();
const setIssueMilestoneMock = vi.fn();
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
      url: route,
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
  vi.doMock('$lib/api/settings', () => ({
    fetchRepositoryPermissions: fetchPermissionsMock,
  }));
  vi.doMock('$lib/dashboard/record-work-visit', () => ({ recordViewedWork: recordViewedWorkMock }));
  vi.doMock('$lib/api/issues', () => ({
    listRepositoryIssues: listIssuesMock,
    getRepositoryIssue: getIssueMock,
    listIssueComments: listCommentsMock,
    createIssueComment: createCommentMock,
    closeRepositoryIssue: closeIssueMock,
    reopenRepositoryIssue: reopenIssueMock,
  }));
  vi.doMock('$lib/api/issue-dependencies', () => ({
    getIssueDependencies: getIssueDependenciesMock,
    changeIssueDependency: vi.fn(),
  }));
  vi.doMock('$lib/api/issue-fields', async (importOriginal) => ({
    ...(await importOriginal<typeof import('$lib/api/issue-fields')>()),
    getIssueFields: vi.fn(async () => ({ fields: [], can_edit: false, restriction: '' })),
  }));
  vi.doMock('$lib/api/issue-duplicates', () => ({
    getIssueDuplicates: getIssueDuplicatesMock,
    changeIssueDuplicate: vi.fn(),
  }));
  vi.doMock('$lib/api/issue-hierarchy', () => ({
    getIssueHierarchy: getIssueHierarchyMock,
    changeSubIssue: vi.fn(),
  }));
  vi.doMock('$lib/api/labels', () => ({
    listRepositoryLabels: listRepositoryLabelsMock,
    listRepositoryMilestones: listRepositoryMilestonesMock,
    searchAssigneeCandidates: searchAssigneeCandidatesMock,
    replaceIssueLabels: replaceIssueLabelsMock,
    replaceIssueAssignees: replaceIssueAssigneesMock,
    setIssueMilestone: setIssueMilestoneMock,
  }));
  mocksInstalled = true;
};

const renderListPage = async (
  overrides: Partial<typeof repository> = {},
  mode: AuthMode = 'authenticated',
  permissionOverrides: Record<string, boolean> = {},
) => {
  installMocks();
  authMode = mode;
  await setIssueInstanceReadOnly(false);
  fetchRepositoryMock.mockResolvedValue({ ...repository, ...overrides });
  listIssuesMock.mockResolvedValue(page([openIssue]));
  fetchPermissionsMock.mockResolvedValue({
    can_view: true,
    can_write: true,
    can_admin: true,
    can_create_issue: true,
    archived: false,
    issues_enabled: true,
    pulls_enabled: true,
    ...permissionOverrides,
  });
  listRepositoryLabelsMock.mockResolvedValue([repositoryLabel]);
  listRepositoryMilestonesMock.mockResolvedValue([repositoryMilestone]);
  const { default: IssuesPage } = await import(
    '../src/routes/[username]/[reponame]/issues/+page.svelte'
  );
  const { default: RepositoryRoute } = await import('./fixtures/RepositoryRoute.svelte');
  return render(RepositoryRoute, { props: { Page: IssuesPage } });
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
  canWrite = true,
  permissionOverrides: Record<string, boolean> = {},
) => {
  installMocks();
  authMode = mode;
  await setIssueInstanceReadOnly(false);
  fetchRepositoryMock.mockResolvedValue(repository);
  fetchPermissionsMock.mockResolvedValue({
    can_view: true,
    can_write: canWrite,
    can_admin: canWrite,
    can_create_issue: canWrite,
    can_comment_on_issue: canWrite,
    archived: false,
    issues_enabled: true,
    pulls_enabled: true,
    ...permissionOverrides,
  });
  getIssueMock.mockResolvedValue(issue);
  getIssueDuplicatesMock.mockResolvedValue({ canonical: null, duplicates: { items: [], total: 0, page: 1, per_page: 20, total_pages: 0 }, can_edit: authMode === 'authenticated' });
  getIssueDependenciesMock.mockResolvedValue({
    blocked_by: [],
    blocks: [],
    can_edit: mode === 'authenticated' && (permissionOverrides.can_write ?? canWrite),
    limit: 100,
  });
  getIssueHierarchyMock.mockResolvedValue({
    parent: null,
    children: [],
    can_edit: mode === 'authenticated' && (permissionOverrides.can_write ?? canWrite),
    limit: 100,
  });
  listCommentsMock.mockResolvedValue(pageComments([comment]));
  listRepositoryLabelsMock.mockResolvedValue([repositoryLabel]);
  listRepositoryMilestonesMock.mockResolvedValue([repositoryMilestone]);
  replaceIssueLabelsMock.mockResolvedValue([repositoryLabel]);
  replaceIssueAssigneesMock.mockResolvedValue([
    { id: assigneeId, username: 'bob' },
  ]);
  setIssueMilestoneMock.mockResolvedValue(repositoryMilestone);
  searchAssigneeCandidatesMock.mockResolvedValue([
    { id: '550e8400-e29b-41d4-a716-446655440023', username: 'carol' },
  ]);
  const { default: IssuePage } = await import(
    '../src/routes/[username]/[reponame]/issues/[issue_id]/+page.svelte'
  );
  return render(IssuePage);
};

describe('issues list page', () => {
  it('lists public issues for anonymous visitors and offers sign-in instead of the new-issue link', async () => {
    const view = await renderListPage({}, 'anonymous');

    expect(await view.findByRole('link', { name: 'Test issue' })).toBeTruthy();
    expect(view.queryByRole('button', { name: 'Create issue' })).toBeNull();
    expect(view.queryByLabelText('Title')).toBeNull();
    expect(
      view
        .getByRole('link', { name: 'Sign in to create an issue' })
        .getAttribute('href'),
    ).toBe('/sign-in?return_to=%2Falice%2Fdemo-repository%2Fissues%2Fnew');
    expect(view.queryByRole('link', { name: 'New issue' })).toBeNull();
    expect(gotoMock).not.toHaveBeenCalled();

    const nav = view.getByRole('navigation', {
      name: 'Repository navigation',
    });
    expect(within(nav).queryByRole('link', { name: 'Settings' })).toBeNull();
  });

  it('keeps an open new-issue draft when instance policy changes', async () => {
    const view = await renderListPage();
    const trigger = await view.findByRole('link', { name: 'New issue' });
    const dialog = view.container.querySelector('dialog');
    if (!dialog) throw new Error('Missing new-issue dialog');
    // jsdom cannot open a native modal; browser coverage checks the real dialog.
    dialog.showModal = () => { dialog.open = true; };

    await fireEvent.click(trigger);
    const form = within(dialog);
    await fireEvent.input(await form.findByRole('textbox', { name: 'Title' }), {
      target: { value: 'Unsent issue' },
    });
    await fireEvent.input(form.getByRole('textbox', { name: 'Description' }), {
      target: { value: 'Keep the **draft**' },
    });
    await fireEvent.click(await form.findByRole('checkbox', { name: 'bug' }));

    await setIssueInstanceReadOnly(true);
    await form.findByText('This instance is read-only. New issues cannot be created.');
    expect(dialog.open).toBe(true);
    expect(view.queryByRole('link', { name: 'New issue' })).toBeNull();
    expect(form.queryByRole('button', { name: 'Create issue' })).toBeNull();
    const description = form.getByRole<HTMLTextAreaElement>('textbox', { name: 'Description' });
    expect(description.readOnly).toBe(true);
    expect(description.value).toBe('Keep the **draft**');

    await setIssueInstanceReadOnly(false);
    expect((await form.findByRole<HTMLInputElement>('textbox', { name: 'Title' })).value).toBe('Unsent issue');
    expect(form.getByRole<HTMLTextAreaElement>('textbox', { name: 'Description' }).value).toBe('Keep the **draft**');
    expect((await form.findByRole<HTMLInputElement>('checkbox', { name: 'bug' })).checked).toBe(true);
  });

  it('loads repository issues using the resolved repository id', async () => {
    const view = await renderListPage();

    expect(await view.findByRole('link', { name: 'Test issue' })).toBeTruthy();
    expect(
      view.getByRole('link', { name: 'New issue' }).getAttribute('href'),
    ).toBe('/alice/demo-repository/issues/new');
    expect(fetchRepositoryMock).toHaveBeenCalledWith(
      'alice',
      'demo-repository',
    );
    expect(listIssuesMock).toHaveBeenCalledWith(repositoryId, {
      state: 'open',
    }, expect.any(AbortSignal));
  });

  it('reloads issues when the state filter changes', async () => {
    const view = await renderListPage();
    await view.findByRole('link', { name: 'Test issue' });
    listIssuesMock.mockResolvedValue(page([closedIssue]));

    await fireEvent.click(view.getByRole('button', { name: 'Closed' }));

    await vi.waitFor(() =>
      expect(listIssuesMock).toHaveBeenLastCalledWith(repositoryId, {
        state: 'closed',
      }, expect.any(AbortSignal)),
    );
  });


  it('requests the next page and returns to page one when filters change', async () => {
    const view = await renderListPage();
    listIssuesMock.mockResolvedValue({ ...page([openIssue]), total: 27, total_pages: 2 });
    await view.findByRole('navigation', { name: 'Issue pages' });
    const earlier = { ...openIssue, title: 'Older issue' };
    listIssuesMock.mockResolvedValue({ ...page([earlier]), page: 2, total: 27, total_pages: 2 });

    const next = view.getByRole('link', { name: 'Next' });
    if (!(next instanceof HTMLAnchorElement)) throw new Error('Missing next page link');
    expect(next.getAttribute('href')).toBe('/alice/demo-repository/issues?page=2');
    // jsdom doesn't run the SvelteKit router. Follow the link through the reactive test URL.
    next.addEventListener('click', (event) => {
      event.preventDefault();
      void gotoMock(next.href);
    }, { once: true });
    await fireEvent.click(next);
    expect(await view.findByRole('link', { name: 'Older issue' })).toBeTruthy();
    expect(view.getByText('Page 2 of 2')).toBeTruthy();
    expect(view.getByRole('link', { name: 'Page 2' }).getAttribute('aria-current')).toBe('page');
    expect(view.queryByRole('link', { name: 'Next' })).toBeNull();
    expect(view.getByText('Next').getAttribute('aria-disabled')).toBe('true');
    expect(listIssuesMock).toHaveBeenLastCalledWith(repositoryId, { state: 'open', page: 2 }, expect.any(AbortSignal));

    listIssuesMock.mockResolvedValue(page([closedIssue]));
    await fireEvent.click(view.getByRole('button', { name: 'Closed' }));
    expect(await view.findByRole('link', { name: closedIssue.title })).toBeTruthy();
    expect(view.queryByRole('navigation', { name: 'Issue pages' })).toBeNull();
    expect(route.search).toBe('?state=closed');
    expect(listIssuesMock).toHaveBeenLastCalledWith(repositoryId, { state: 'closed' }, expect.any(AbortSignal));
    expect(listRepositoryLabelsMock).toHaveBeenCalledTimes(1);
    expect(listRepositoryMilestonesMock).toHaveBeenCalledTimes(1);
  });

  it('never lets a superseded issue request replace newer filter results', async () => {
    const view = await renderListPage();
    await view.findByRole('link', { name: 'Test issue' });
    let finishOld = () => {};
    listIssuesMock.mockImplementationOnce(() => new Promise((resolve) => {
      finishOld = () => resolve(page([closedIssue]));
    }));
    await fireEvent.click(view.getByRole('button', { name: 'Closed' }));
    const outdated = listIssuesMock.mock.lastCall?.[2] as AbortSignal;
    expect(outdated.aborted).toBe(false);
    const latestIssue = { ...openIssue, title: 'Latest filter result' };
    listIssuesMock.mockResolvedValue(page([latestIssue]));
    await fireEvent.click(view.getByRole('button', { name: 'All' }));
    expect(await view.findByRole('link', { name: latestIssue.title })).toBeTruthy();
    expect(outdated.aborted).toBe(true);
    finishOld();
    await Promise.resolve();
    expect(view.queryByRole('link', { name: closedIssue.title })).toBeNull();
    expect(view.getByRole('link', { name: latestIssue.title })).toBeTruthy();
  });

  it('hides the new-issue link without create permission', async () => {
    const view = await renderListPage({}, 'authenticated', {
      can_create_issue: false,
    });

    expect(await view.findByRole('link', { name: 'Test issue' })).toBeTruthy();
    await vi.waitFor(() =>
      expect(view.queryByRole('link', { name: 'New issue' })).toBeNull(),
    );
  });

  it('shows a notice instead of the form when issues are disabled', async () => {
    const view = await renderListPage({ issues_enabled: false });

    expect(await view.findByText('Issues are disabled')).toBeTruthy();
    expect(view.queryByRole('button', { name: 'Create issue' })).toBeNull();
    expect(view.queryByRole('link', { name: 'New issue' })).toBeNull();
    expect(listIssuesMock).not.toHaveBeenCalled();
  });

  it('renders label chips, assignees, and the milestone on each row', async () => {
    const view = await renderListPage();
    await view.findByRole('link', { name: 'Test issue' });
    listIssuesMock.mockResolvedValue(page([issueWithRelations]));

    await fireEvent.click(view.getByRole('button', { name: 'All' }));

    expect(await view.findByText(/Assigned to\s+bob/)).toBeTruthy();
    expect(view.getByText(/Milestone:\s+v1\.0/)).toBeTruthy();
    expect(view.getAllByText('bug').length).toBeGreaterThan(0);
  });

  it('filters issues by label', async () => {
    const view = await renderListPage();
    await view.findByRole('link', { name: 'Test issue' });

    await fireEvent.click(view.getByRole('button', { name: 'bug' }));

    await vi.waitFor(() =>
      expect(listIssuesMock).toHaveBeenLastCalledWith(
        repositoryId,
        expect.objectContaining({ labels: [labelId] }),
        expect.any(AbortSignal),
      ),
    );
  });

  it('filters issues by milestone', async () => {
    const view = await renderListPage();
    await view.findByRole('link', { name: 'Test issue' });

    await fireEvent.change(view.getByLabelText('Filter by milestone'), {
      target: { value: milestoneId },
    });

    await vi.waitFor(() =>
      expect(listIssuesMock).toHaveBeenLastCalledWith(
        repositoryId,
        expect.objectContaining({ milestone: milestoneId }),
        expect.any(AbortSignal),
      ),
    );
  });

  it('filters issues by assignee after a user lookup', async () => {
    const view = await renderListPage();
    await view.findByRole('link', { name: 'Test issue' });
    searchAssigneeCandidatesMock.mockResolvedValue([
      { id: assigneeId, username: 'bob' },
    ]);

    await fireEvent.input(view.getByLabelText('Filter by assignee username'), {
      target: { value: 'bob' },
    });
    await fireEvent.click(view.getByRole('button', { name: 'Find' }));
    const match = await view.findByRole('button', { name: 'bob' });
    await fireEvent.click(match);

    await vi.waitFor(() =>
      expect(listIssuesMock).toHaveBeenLastCalledWith(
        repositoryId,
        expect.objectContaining({ assignee: assigneeId }),
        expect.any(AbortSignal),
      ),
    );
  });

  it('submits a case-insensitive search query', async () => {
    const view = await renderListPage();
    await view.findByRole('link', { name: 'Test issue' });

    await fireEvent.input(view.getByLabelText('Search issues'), {
      target: { value: '  login  ' },
    });
    await fireEvent.click(view.getByRole('button', { name: 'Search' }));
    expect(route.search).toBe('?q=login');

    await vi.waitFor(() =>
      expect(listIssuesMock).toHaveBeenLastCalledWith(
        repositoryId,
        expect.objectContaining({ q: 'login' }),
        expect.any(AbortSignal),
      ),
    );
  });
});

describe('issue detail page', () => {
  it('shows a hierarchy load failure and retries without hiding the issue or discussion', async () => {
    getIssueHierarchyMock.mockRejectedValueOnce(new Error('Issue relationships API returned 503'));
    const view = await renderDetailPage();
    const relationships = within(await view.findByRole('region', { name: 'Issue relationships' }));
    expect((await relationships.findByRole('alert')).textContent).toContain('Could not load issue relationships.');
    expect(relationships.queryByText('No sub-issues yet.')).toBeNull();
    expect(view.getByRole('heading', { name: openIssue.title })).toBeTruthy();
    expect(view.getByRole('region', { name: 'Comments' }).textContent).toContain(comment.body);

    await fireEvent.click(relationships.getByRole('button', { name: /^Retry$/ }));
    expect(await relationships.findByText('No sub-issues yet.')).toBeTruthy();
    expect(relationships.queryByRole('alert')).toBeNull();
    expect(getIssueHierarchyMock).toHaveBeenCalledTimes(2);
    expect(getIssueHierarchyMock).toHaveBeenLastCalledWith(repositoryId, issueId, expect.any(AbortSignal));
  });
  it('respects comment access independently of intake and metadata controls', async () => {
    const view = await renderDetailPage(openIssue, 'authenticated', false, { can_comment_on_issue: true });
    await view.findByRole('heading', { name: openIssue.title });
    expect(view.getByRole('button', { name: 'Close issue' })).toBeTruthy();
    expect(view.getByRole('button', { name: 'Comment' })).toBeTruthy();
    expect(view.queryByRole('link', { name: 'New issue' })).toBeNull();
    expect(view.queryByLabelText('Search users to assign')).toBeNull();
  });

  it('does not fall back to write access after an explicit discussion denial', async () => {
    const view = await renderDetailPage(openIssue, 'authenticated', true, { can_comment_on_issue: false });
    await view.findByRole('heading', { name: openIssue.title });
    expect(view.queryByLabelText('Add a comment')).toBeNull();
    expect(view.queryByRole('button', { name: 'Close issue' })).toBeNull();
    expect(view.getByLabelText('Search users to assign')).toBeTruthy();
  });

  it('renders public usernames without inventing missing authors or exposing comment identifiers', async () => {
    const issue = { ...openIssue, author_username: 'alice' };
    const view = await renderDetailPage(issue);
    const description = await view.findByRole('region', { name: 'Issue description' });
    expect(within(description).getByText('alice')).toBeTruthy();
    const replies = view.getByRole('region', { name: 'Comments' });
    expect(replies.textContent).toContain('A comment body');
    expect(replies.textContent).not.toContain(commentId.slice(0, 7));
    expect(replies.textContent).not.toContain('alice');
  });

  it('merges further pages, retries a failed request, and places the close among real comments', async () => {
    const later = { ...comment, id: 'later', body: 'After close', created_at: '2026-07-27T14:00:00Z' };
    const latest = { ...later, id: 'latest', body: 'New reply', created_at: '2026-07-27T15:00:00Z' };
    listCommentsMock
      .mockResolvedValueOnce({ ...pageComments([comment]), total: 2, total_pages: 2 })
      .mockRejectedValueOnce(new Error('Could not fetch replies'))
      .mockResolvedValueOnce({ ...pageComments([later, latest]), page: 2, total_pages: 2, total: 3 });
    createCommentMock.mockResolvedValueOnce(latest);
    const issue = { ...closedIssue, closed_at: '2026-07-27T12:00:00Z' };
    const view = await renderDetailPage(issue);
    const replies = await view.findByRole('region', { name: 'Comments' });
    const more = () => within(replies).getByRole('button', { name: 'Load more comments' });
    await fireEvent.input(view.getByLabelText('Add a comment'), { target: { value: latest.body } });
    await fireEvent.click(view.getByRole('button', { name: 'Comment' }));
    await view.findByText(latest.body);
    await fireEvent.click(more());
    expect(await view.findByText('Could not fetch replies')).toBeTruthy();
    await fireEvent.click(more());
    await view.findByText(later.body);
    expect(listCommentsMock).toHaveBeenLastCalledWith(issueId, { page: 2, perPage: 100 });
    expect(view.queryByText('Could not fetch replies')).toBeNull();
    expect(view.getAllByText(latest.body)).toHaveLength(1);
    expect(view.getByText('3 comments')).toBeTruthy();
    expect(replies.textContent).toMatch(/A comment body.*Issue closed.*After close.*New reply/s);
  });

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

  it('keeps existing issue content and the unsent reply when the instance becomes read-only', async () => {
    const view = within((await renderDetailPage(issueWithRelations)).container);
    const commentBox = await view.findByRole<HTMLTextAreaElement>('textbox', { name: 'Add a comment' });
    await fireEvent.input(commentBox, { target: { value: '**Unsent** reply' } });
    await setIssueInstanceReadOnly(true);

    const retained = await view.findByRole<HTMLTextAreaElement>('textbox', { name: 'Unsent comment' });
    expect(retained.readOnly).toBe(true);
    expect(retained.value).toBe('**Unsent** reply');
    expect(view.getByText('A comment body')).toBeTruthy();
    expect(view.getByText('bob')).toBeTruthy();
    expect(view.getByText('v1.0')).toBeTruthy();
    expect(view.queryByRole('checkbox')).toBeNull();
    expect(view.queryByRole('link', { name: 'New issue' })).toBeNull();
    expect(view.queryByRole('button', { name: 'Close issue' })).toBeNull();
    expect(view.queryByRole('button', { name: 'Add to to-do list' })).toBeNull();
    expect(createCommentMock).not.toHaveBeenCalled();
    expect(closeIssueMock).not.toHaveBeenCalled();

    await setIssueInstanceReadOnly(false);
    expect((await view.findByRole<HTMLTextAreaElement>('textbox', { name: 'Add a comment' })).value).toBe('**Unsent** reply');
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

  it('reopens a closed issue through the reopen endpoint', async () => {
    const view = await renderDetailPage(closedIssue);
    await view.findByRole('heading', { name: 'Test issue' });
    reopenIssueMock.mockResolvedValue(openIssue);

    await fireEvent.click(view.getByRole('button', { name: 'Reopen issue' }));

    await vi.waitFor(() =>
      expect(reopenIssueMock).toHaveBeenCalledWith(repositoryId, issueId),
    );
    expect(
      await view.findByRole('button', { name: 'Close issue' }),
    ).toBeTruthy();
  });

  it('shows a comment error and retries the failed mutation', async () => {
    const view = await renderDetailPage();
    await view.findByRole('heading', { name: 'Test issue' });
    createCommentMock.mockRejectedValueOnce(
      new Error('Comment API returned 500'),
    );

    await fireEvent.input(view.getByLabelText('Add a comment'), {
      target: { value: 'Retry me' },
    });
    await fireEvent.click(view.getByRole('button', { name: 'Comment' }));

    expect((await view.findByRole('alert')).textContent).toContain(
      'Comment API returned 500',
    );

    const retry = {
      ...comment,
      id: '550e8400-e29b-41d4-a716-446655440012',
      body: 'Retry me',
    };
    createCommentMock.mockResolvedValueOnce(retry);
    await fireEvent.click(view.getByRole('button', { name: 'Comment' }));

    await vi.waitFor(() => expect(createCommentMock).toHaveBeenCalledTimes(2));
    expect(await view.findByText('Retry me')).toBeTruthy();
  });

  it('restores the issue state when close fails and allows a retry', async () => {
    const view = await renderDetailPage();
    await view.findByRole('heading', { name: 'Test issue' });
    closeIssueMock.mockRejectedValueOnce(new Error('Issue API returned 500'));

    await fireEvent.click(view.getByRole('button', { name: 'Close issue' }));

    expect((await view.findByRole('alert')).textContent).toContain(
      'Issue API returned 500',
    );
    expect(view.getByRole('button', { name: 'Close issue' })).toBeTruthy();

    closeIssueMock.mockResolvedValueOnce(closedIssue);
    await fireEvent.click(view.getByRole('button', { name: 'Close issue' }));

    await vi.waitFor(() => expect(closeIssueMock).toHaveBeenCalledTimes(2));
    expect(
      await view.findByRole('button', { name: 'Reopen issue' }),
    ).toBeTruthy();
  });

  it('shows read-only labels, assignees, and milestone to anonymous visitors', async () => {
    const view = await renderDetailPage(issueWithRelations, 'anonymous');

    expect(await view.findByRole('heading', { name: 'Test issue' })).toBeTruthy();
    expect(view.getAllByText('bug').length).toBeGreaterThan(0);
    expect(view.getByText('bob')).toBeTruthy();
    expect(view.getByText('v1.0')).toBeTruthy();
    expect(view.queryByRole('checkbox')).toBeNull();
    expect(view.queryByLabelText('Search users to assign')).toBeNull();
  });

  it('hides relation controls from authenticated users without write access', async () => {
    const view = await renderDetailPage(issueWithRelations, 'authenticated', false);

    await view.findByRole('heading', { name: 'Test issue' });
    expect(view.queryByRole('checkbox')).toBeNull();
    expect(view.queryByLabelText('Change milestone')).toBeNull();
    expect(view.queryByLabelText('Add a comment')).toBeNull();
    expect(view.queryByRole('button', { name: 'Close issue' })).toBeNull();
  });

  it('removes a label through the replace endpoint', async () => {
    const view = await renderDetailPage(issueWithRelations);
    await view.findByRole('heading', { name: 'Test issue' });

    await fireEvent.click(view.getByRole('checkbox', { name: /bug/ }));

    await vi.waitFor(() =>
      expect(replaceIssueLabelsMock).toHaveBeenCalledWith(
        repositoryId,
        issueId,
        [],
      ),
    );
  });

  it('adds an assignee through the replace endpoint', async () => {
    const view = await renderDetailPage(issueWithRelations);
    await view.findByRole('heading', { name: 'Test issue' });
    const carolId = '550e8400-e29b-41d4-a716-446655440023';

    await fireEvent.input(view.getByLabelText('Search users to assign'), {
      target: { value: 'carol' },
    });
    await fireEvent.click(view.getByRole('button', { name: 'Find' }));
    const match = await view.findByRole('button', { name: 'carol' });
    await fireEvent.click(match);

    await vi.waitFor(() =>
      expect(replaceIssueAssigneesMock).toHaveBeenCalledWith(
        repositoryId,
        issueId,
        [assigneeId, carolId],
      ),
    );
  });

  it('removes an assignee through the replace endpoint', async () => {
    const view = await renderDetailPage(issueWithRelations);
    await view.findByRole('heading', { name: 'Test issue' });

    await fireEvent.click(
      view.getByRole('button', { name: 'Remove assignee bob' }),
    );

    await vi.waitFor(() =>
      expect(replaceIssueAssigneesMock).toHaveBeenCalledWith(
        repositoryId,
        issueId,
        [],
      ),
    );
  });

  it('clears the milestone through the milestone endpoint', async () => {
    const view = await renderDetailPage(issueWithRelations);
    await view.findByRole('heading', { name: 'Test issue' });

    await fireEvent.change(view.getByLabelText('Change milestone'), {
      target: { value: '' },
    });

    await vi.waitFor(() =>
      expect(setIssueMilestoneMock).toHaveBeenCalledWith(
        repositoryId,
        issueId,
        null,
      ),
    );
  });

  it('reports relation mutation failures', async () => {
    const view = await renderDetailPage(issueWithRelations);
    await view.findByRole('heading', { name: 'Test issue' });
    replaceIssueLabelsMock.mockRejectedValueOnce(new Error('Label API returned 500'));

    await fireEvent.click(view.getByRole('checkbox', { name: /bug/ }));

    expect((await view.findByRole('alert')).textContent).toContain(
      'Label API returned 500',
    );
  });
});
