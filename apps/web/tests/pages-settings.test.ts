import { cleanup, fireEvent, render, within } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';

const repositoryId = '550e8400-e29b-41d4-a716-446655440000';
const ownerId = '550e8400-e29b-41d4-a716-446655440002';

const settings = {
  repository: {
    id: repositoryId,
    project_id: '550e8400-e29b-41d4-a716-446655440001',
    slug: 'demo',
    description: 'A demo repository',
    visibility: 'private',
    archived: false,
    issues_enabled: true,
    pulls_enabled: true,
    provisioning_state: 'active',
    lore_remote_name: 'alice/demo',
    lore_remote_url: null,
    created_at: '2026-01-15T10:30:00Z',
  },
  owner: { id: ownerId, username: 'alice' },
  collaborators: [
    {
      id: '550e8400-e29b-41d4-a716-446655440003',
      repository_id: repositoryId,
      user_id: '550e8400-e29b-41d4-a716-446655440004',
      username: 'bob',
      role: 'read',
      created_at: '2026-01-15T10:30:00Z',
    },
  ],
  storage: {
    storage_bytes: 2048,
    revision_count: 4,
    latest_revision: 'abcdef1234567890',
    stats_available: true,
  },
  default_branch_supported: false,
};

const deleteMock = vi.fn().mockResolvedValue(undefined);
const archiveMock = vi.fn().mockResolvedValue(undefined);
const transferMock = vi.fn().mockResolvedValue(undefined);
const searchUsersMock = vi.fn().mockResolvedValue([]);
const gotoMock = vi.fn().mockResolvedValue(undefined);

const labelId = '550e8400-e29b-41d4-a716-446655440010';
const milestoneId = '550e8400-e29b-41d4-a716-446655440011';

const labelFixture = {
  id: labelId,
  repository_id: repositoryId,
  name: 'bug',
  color: '#d73a4a',
  description: 'Something is broken',
  created_at: '2026-01-15T10:30:00Z',
};

const milestoneFixture = {
  id: milestoneId,
  repository_id: repositoryId,
  title: 'v1.0',
  description: 'First release',
  due_date: '2026-06-01T00:00:00Z',
  state: 'open',
  created_at: '2026-01-15T10:30:00Z',
  closed_at: null,
};

const listLabelsMock = vi.fn().mockResolvedValue([labelFixture]);
const listMilestonesMock = vi.fn().mockResolvedValue([milestoneFixture]);
const createLabelMock = vi.fn().mockResolvedValue({
  ...labelFixture,
  id: '550e8400-e29b-41d4-a716-446655440012',
  name: 'feature',
});
const updateLabelMock = vi.fn().mockResolvedValue({
  ...labelFixture,
  name: 'defect',
});
const deleteLabelMock = vi.fn().mockResolvedValue(undefined);
const createMilestoneMock = vi.fn().mockResolvedValue({
  ...milestoneFixture,
  id: '550e8400-e29b-41d4-a716-446655440013',
  title: 'v2.0',
});
const updateMilestoneMock = vi.fn().mockResolvedValue({
  ...milestoneFixture,
  state: 'closed',
});
const deleteMilestoneMock = vi.fn().mockResolvedValue(undefined);

const loadPage = async () => {
  vi.doMock('$app/navigation', () => ({ goto: gotoMock }));
  vi.doMock('$app/state', () => ({
    page: {
      params: { username: 'alice', reponame: 'demo' },
      url: new URL('http://localhost/alice/demo/settings'),
    },
  }));
  vi.doMock('$lib/auth.svelte', () => ({
    authState: { status: 'authenticated', isAuthenticated: true },
    initialiseAuth: vi.fn(),
  }));
  vi.doMock('$lib/api/repos', () => ({
    fetchRepositoryByOwnerAndSlug: vi.fn().mockResolvedValue({
      id: repositoryId,
      slug: 'demo',
      owner: 'alice',
      visibility: 'private',
      provisioning_state: 'active',
      lore_remote_name: 'alice/demo',
      lore_remote_url: null,
      created_at: '2026-01-15T10:30:00Z',
    }),
  }));
  vi.doMock('$lib/api/settings', () => ({
    fetchRepositorySettings: vi.fn().mockResolvedValue(settings),
    updateRepositorySettings: vi.fn().mockResolvedValue(settings),
    searchUsers: searchUsersMock,
    addCollaborator: vi.fn(),
    updateCollaborator: vi.fn(),
    removeCollaborator: vi.fn(),
    archiveRepository: archiveMock,
    unarchiveRepository: vi.fn(),
    transferRepository: transferMock,
    deleteRepository: deleteMock,
  }));
  vi.doMock('$lib/api/labels', () => ({
    listRepositoryLabels: listLabelsMock,
    listRepositoryMilestones: listMilestonesMock,
    createRepositoryLabel: createLabelMock,
    updateRepositoryLabel: updateLabelMock,
    deleteRepositoryLabel: deleteLabelMock,
    createRepositoryMilestone: createMilestoneMock,
    updateRepositoryMilestone: updateMilestoneMock,
    deleteRepositoryMilestone: deleteMilestoneMock,
  }));
  const { default: SettingsPage } = await import(
    '../src/routes/[username]/[reponame]/settings/+page.svelte'
  );
  return render(SettingsPage);
};

afterEach(() => {
  cleanup();
  vi.doUnmock('$app/navigation');
  vi.doUnmock('$app/state');
  vi.doUnmock('$lib/auth.svelte');
  vi.doUnmock('$lib/api/repos');
  vi.doUnmock('$lib/api/settings');
  vi.doUnmock('$lib/api/labels');
});

describe('repository settings page', () => {
  it('renders general, access, labels, milestones, storage, and danger sections', async () => {
    const view = await loadPage();
    expect(await view.findByRole('heading', { name: 'Repository settings' })).toBeTruthy();
    expect(view.getByRole('heading', { name: 'General' })).toBeTruthy();
    expect(view.getByRole('heading', { name: 'Access management' })).toBeTruthy();
    expect(view.getByRole('heading', { name: 'Labels' })).toBeTruthy();
    expect(view.getByRole('heading', { name: 'Milestones' })).toBeTruthy();
    expect(view.getByRole('heading', { name: 'Storage' })).toBeTruthy();
    expect(view.getByRole('heading', { name: 'Danger zone' })).toBeTruthy();
    expect(view.getByDisplayValue('demo')).toBeTruthy();
    expect(view.getByDisplayValue('A demo repository')).toBeTruthy();
    expect(view.getByText('bob')).toBeTruthy();
    expect(view.getByText('2.0 KB')).toBeTruthy();
    expect(view.getByText('bug')).toBeTruthy();
    expect(view.getByText('v1.0')).toBeTruthy();
    expect(view.queryByText('Pull requests enabled')).toBeNull();
  });

  it('creates, edits, and deletes a label', async () => {
    const view = await loadPage();
    await view.findByRole('heading', { name: 'Labels' });
    const section = view.getByRole('region', { name: 'Labels' });

    await fireEvent.input(within(section).getByLabelText('Name'), {
      target: { value: 'feature' },
    });
    await fireEvent.click(
      within(section).getByRole('button', { name: 'Create label' }),
    );
    await vi.waitFor(() =>
      expect(createLabelMock).toHaveBeenCalledWith(repositoryId, {
        name: 'feature',
        color: '#1f6feb',
        description: '',
      }),
    );
    expect(await within(section).findByText('Created label feature.')).toBeTruthy();

    await fireEvent.click(
      within(within(section).getByRole('row', { name: /bug/ })).getByRole('button', {
        name: 'Edit',
      }),
    );
    const editForm = within(section).getByRole('form', { name: 'Edit label' });
    await fireEvent.input(within(editForm).getByLabelText('Name'), {
      target: { value: 'defect' },
    });
    await fireEvent.click(within(editForm).getByRole('button', { name: 'Save' }));
    await vi.waitFor(() =>
      expect(updateLabelMock).toHaveBeenCalledWith(repositoryId, labelId, {
        name: 'defect',
        color: '#d73a4a',
        description: 'Something is broken',
      }),
    );

    await fireEvent.click(
      within(within(section).getByRole('row', { name: /defect/ })).getByRole(
        'button',
        { name: 'Delete' },
      ),
    );
    await vi.waitFor(() =>
      expect(deleteLabelMock).toHaveBeenCalledWith(repositoryId, labelId),
    );
  });

  it('creates and edits a milestone', async () => {
    const view = await loadPage();
    await view.findByRole('heading', { name: 'Milestones' });
    const section = view.getByRole('region', { name: 'Milestones' });

    await fireEvent.input(within(section).getByLabelText('Title'), {
      target: { value: 'v2.0' },
    });
    await fireEvent.input(within(section).getByLabelText('Due date'), {
      target: { value: '2026-08-01' },
    });
    await fireEvent.click(
      within(section).getByRole('button', { name: 'Create milestone' }),
    );
    await vi.waitFor(() =>
      expect(createMilestoneMock).toHaveBeenCalledWith(repositoryId, {
        title: 'v2.0',
        description: '',
        due_date: '2026-08-01',
      }),
    );

    const row = within(section).getByRole('row', { name: /v1\.0/ });
    await fireEvent.click(within(row).getByRole('button', { name: 'Edit' }));
    const editForm = within(section).getByRole('form', { name: 'Edit milestone' });
    await fireEvent.change(within(editForm).getByLabelText('Milestone state'), {
      target: { value: 'closed' },
    });
    await fireEvent.click(within(editForm).getByRole('button', { name: 'Save' }));
    await vi.waitFor(() =>
      expect(updateMilestoneMock).toHaveBeenCalledWith(
        repositoryId,
        milestoneId,
        expect.objectContaining({ state: 'closed', title: 'v1.0' }),
      ),
    );
  });

  it('requires the exact repository name before deletion', async () => {
    const view = await loadPage();
    await view.findByRole('heading', { name: 'Repository settings' });
    await fireEvent.click(view.getByRole('button', { name: 'Delete repository' }));
    const dialog = view.getByRole('dialog');
    const confirm = within(dialog).getByRole('button', { name: 'Permanently delete' });
    expect((confirm as HTMLButtonElement).disabled).toBe(true);

    const input = within(dialog).getByLabelText('Repository name');
    await fireEvent.input(input, { target: { value: 'wrong' } });
    expect((confirm as HTMLButtonElement).disabled).toBe(true);

    await fireEvent.input(input, { target: { value: 'demo' } });
    expect((confirm as HTMLButtonElement).disabled).toBe(false);
    await fireEvent.click(confirm);
    expect(deleteMock).toHaveBeenCalledWith(repositoryId, 'demo');
  });

  it('opens the archive confirmation dialog', async () => {
    const view = await loadPage();
    await view.findByRole('heading', { name: 'Repository settings' });
    await fireEvent.click(view.getByRole('button', { name: 'Archive' }));
    const dialog = view.getByRole('dialog');
    expect(within(dialog).getByText(/remain readable/i)).toBeTruthy();
    await fireEvent.click(within(dialog).getByRole('button', { name: 'Archive' }));
    expect(archiveMock).toHaveBeenCalledWith(repositoryId);
  });

  it('transfers ownership to a searched user', async () => {
    searchUsersMock.mockResolvedValueOnce([
      { id: '550e8400-e29b-41d4-a716-446655440099', username: 'carol' },
    ]);
    const view = await loadPage();
    await view.findByRole('heading', { name: 'Repository settings' });
    await fireEvent.click(view.getByRole('button', { name: 'Transfer' }));
    const dialog = view.getByRole('dialog');
    await fireEvent.input(within(dialog).getByLabelText('Search users to transfer to'), {
      target: { value: 'ca' },
    });
    await fireEvent.submit(within(dialog).getByRole('button', { name: 'Search' }).closest('form') as HTMLFormElement);
    await within(dialog).findByText('carol');
    await fireEvent.click(within(dialog).getByRole('button', { name: 'Select' }));
    await fireEvent.click(within(dialog).getByRole('button', { name: 'Transfer to carol' }));
    expect(transferMock).toHaveBeenCalledWith(
      repositoryId,
      '550e8400-e29b-41d4-a716-446655440099',
    );
    expect(gotoMock).toHaveBeenCalledWith('/carol/demo');
  });
});
