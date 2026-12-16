import { cleanup, fireEvent, render, within } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { setIssueInstanceReadOnly } from './fixtures/issue-instance-policy';

const repositoryId = '550e8400-e29b-41d4-a716-446655440001';
const issueId = '550e8400-e29b-41d4-a716-446655440000';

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

const issue = {
  id: issueId,
  repository_id: repositoryId,
  title: 'New bug',
  body: 'Something broke',
  state: 'open',
  author_id: '550e8400-e29b-41d4-a716-446655440003',
  created_at: '2026-07-27T10:00:00Z',
  updated_at: '2026-07-27T10:00:00Z',
};

type AuthMode = 'authenticated' | 'anonymous';
let authMode: AuthMode = 'authenticated';
let mocksInstalled = false;

const gotoMock = vi.fn();
const fetchRepositoryMock = vi.fn();
const fetchPermissionsMock = vi.fn();
const createIssueMock = vi.fn();

const installMocks = (): void => {
  if (mocksInstalled) return;
  vi.doMock('$app/navigation', () => ({ goto: gotoMock }));
  vi.doMock('$app/state', () => ({
    page: {
      params: { username: 'alice', reponame: 'demo-repository' },
      url: new URL('http://localhost/alice/demo-repository/issues/new'),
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
  vi.doMock('$lib/api/issues', () => ({
    createRepositoryIssue: createIssueMock,
  }));
  mocksInstalled = true;
};

const renderNewPage = async (
  mode: AuthMode = 'authenticated',
  options: {
    repositoryOverrides?: Partial<typeof repository>;
    permissionOverrides?: Record<string, boolean>;
  } = {},
) => {
  installMocks();
  authMode = mode;
  await setIssueInstanceReadOnly(false);
  fetchRepositoryMock.mockResolvedValue({
    ...repository,
    ...options.repositoryOverrides,
  });
  fetchPermissionsMock.mockResolvedValue({
    can_view: true,
    can_write: true,
    can_admin: true,
    can_create_issue: true,
    archived: false,
    issues_enabled: true,
    pulls_enabled: true,
    ...options.permissionOverrides,
  });
  const { default: NewIssuePage } = await import(
    '../src/routes/[username]/[reponame]/issues/new/+page.svelte'
  );
  return render(NewIssuePage);
};

afterEach(() => {
  cleanup();
  gotoMock.mockReset();
  createIssueMock.mockReset();
});

describe('new issue page', () => {
  it('creates an issue and navigates to it', async () => {
    const view = await renderNewPage();
    createIssueMock.mockResolvedValue(issue);

    await view.findByRole('heading', { name: 'New issue' });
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
    await vi.waitFor(() =>
      expect(gotoMock).toHaveBeenCalledWith(
        `/alice/demo-repository/issues/${issueId}`,
      ),
    );
  });

  it('preserves a direct-link draft without providing a submit action in read-only mode', async () => {
    const view = within((await renderNewPage()).container);
    const title = await view.findByRole<HTMLInputElement>('textbox', { name: 'Title' });
    await fireEvent.input(title, { target: { value: 'Still unsent' } });
    await setIssueInstanceReadOnly(true);
    await view.findByText('This instance is read-only. New issues cannot be created.');
    expect(view.getByRole<HTMLInputElement>('textbox', { name: 'Title' }).readOnly).toBe(true);
    expect(view.queryByRole('button', { name: 'Create issue' })).toBeNull();
    expect(createIssueMock).not.toHaveBeenCalled();
    await setIssueInstanceReadOnly(false);
    expect((await view.findByRole<HTMLInputElement>('textbox', { name: 'Title' })).value).toBe('Still unsent');
  });

  it('validates the title before enabling submission', async () => {
    const view = await renderNewPage();
    await view.findByRole('heading', { name: 'New issue' });

    const submit = view.getByRole('button', { name: 'Create issue' });
    expect(submit.hasAttribute('disabled')).toBe(true);

    await fireEvent.input(view.getByLabelText('Title'), {
      target: { value: '   ' },
    });
    expect(submit.hasAttribute('disabled')).toBe(true);
    expect(createIssueMock).not.toHaveBeenCalled();

    await fireEvent.input(view.getByLabelText('Title'), {
      target: { value: 'Valid title' },
    });
    expect(submit.hasAttribute('disabled')).toBe(false);
  });

  it('shows a server error and retries the failed create', async () => {
    const view = await renderNewPage();
    await view.findByRole('heading', { name: 'New issue' });
    createIssueMock.mockRejectedValueOnce(new Error('Issue API returned 500'));

    await fireEvent.input(view.getByLabelText('Title'), {
      target: { value: 'New bug' },
    });
    await fireEvent.click(view.getByRole('button', { name: 'Create issue' }));

    expect((await view.findByRole('alert')).textContent).toContain(
      'Issue API returned 500',
    );
    expect(gotoMock).not.toHaveBeenCalled();

    createIssueMock.mockResolvedValueOnce(issue);
    await fireEvent.click(view.getByRole('button', { name: 'Create issue' }));

    await vi.waitFor(() => expect(createIssueMock).toHaveBeenCalledTimes(2));
    await vi.waitFor(() =>
      expect(gotoMock).toHaveBeenCalledWith(
        `/alice/demo-repository/issues/${issueId}`,
      ),
    );
  });

  it('gates anonymous visitors with a sign-in link', async () => {
    const view = await renderNewPage('anonymous');

    expect(
      await view.findByRole('heading', { name: 'Sign in to create an issue' }),
    ).toBeTruthy();
    expect(view.queryByLabelText('Title')).toBeNull();
    expect(
      view.getByRole('link', { name: 'Sign in' }).getAttribute('href'),
    ).toBe('/sign-in?return_to=%2Falice%2Fdemo-repository%2Fissues%2Fnew');
  });

  it('blocks authenticated users without create permission', async () => {
    const view = await renderNewPage('authenticated', {
      permissionOverrides: { can_create_issue: false },
    });

    expect(
      await view.findByRole('heading', {
        name: 'You cannot create issues here',
      }),
    ).toBeTruthy();
    expect(view.queryByLabelText('Title')).toBeNull();
  });

  it('does not offer the form when issues are disabled', async () => {
    const view = await renderNewPage('authenticated', {
      repositoryOverrides: { issues_enabled: false },
      permissionOverrides: { issues_enabled: false },
    });

    expect(await view.findByText('Issues are disabled')).toBeTruthy();
    expect(view.queryByLabelText('Title')).toBeNull();
  });
});
