import { cleanup, fireEvent, render, within } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';

const repositoryId = '550e8400-e29b-41d4-a716-446655440000';
const ownerId = '550e8400-e29b-41d4-a716-446655440002';

const bobCollaborator = {
  id: '550e8400-e29b-41d4-a716-446655440003',
  repository_id: repositoryId,
  user_id: '550e8400-e29b-41d4-a716-446655440004',
  username: 'bob',
  role: 'read',
  created_at: '2026-01-15T10:30:00Z',
};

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
    bobCollaborator,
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
const updateSettingsMock = vi.fn().mockResolvedValue(settings);
const gotoMock = vi.fn().mockResolvedValue(undefined);

const labelId = '550e8400-e29b-41d4-a716-446655440010';

const labelFixture = {
  id: labelId,
  repository_id: repositoryId,
  name: 'bug',
  color: '#d73a4a',
  description: 'Something is broken',
  created_at: '2026-01-15T10:30:00Z',
};

const listLabelsMock = vi.fn().mockResolvedValue([labelFixture]);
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
const addCollaboratorMock = vi.fn().mockResolvedValue(undefined);
const updateCollaboratorMock = vi.fn().mockResolvedValue(undefined);
const removeCollaboratorMock = vi.fn().mockResolvedValue(undefined);
const settingsMock = vi.fn().mockResolvedValue(settings);

const routeComponents = {
  general: () => import('../src/routes/[username]/[reponame]/settings/+page.svelte'),
  repository: () => import('../src/routes/[username]/[reponame]/settings/repository/+page.svelte'),
  access: () => import('../src/routes/[username]/[reponame]/settings/access/+page.svelte'),
  labels: () => import('../src/routes/[username]/[reponame]/settings/labels/+page.svelte'),
};

const loadPage = async (route: keyof typeof routeComponents = 'general') => {
  vi.doMock('$app/navigation', () => ({ goto: gotoMock }));
  vi.doMock('$app/state', () => ({
    page: {
      params: { username: 'alice', reponame: 'demo' },
      url: new URL(`http://localhost/alice/demo/settings${route === 'general' ? '' : `/${route}`}`),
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
    fetchRepositorySettings: settingsMock,
    updateRepositorySettings: updateSettingsMock,
    searchUsers: searchUsersMock,
    addCollaborator: addCollaboratorMock,
    updateCollaborator: updateCollaboratorMock,
    removeCollaborator: removeCollaboratorMock,
    archiveRepository: archiveMock,
    unarchiveRepository: vi.fn(),
    transferRepository: transferMock,
    deleteRepository: deleteMock,
  }));
  vi.doMock('$lib/api/labels', () => ({
    listRepositoryLabels: listLabelsMock,
    createRepositoryLabel: createLabelMock,
    updateRepositoryLabel: updateLabelMock,
    deleteRepositoryLabel: deleteLabelMock,
  }));
  const { default: SettingsPage } = await routeComponents[route]();
  return render(SettingsPage);
};

function stubNativeConfirmation(view: Awaited<ReturnType<typeof loadPage>>): void {
  const dialog = view.container.querySelector('dialog');
  if (!dialog) throw new Error('Missing repository confirmation dialog');
  // jsdom cannot drive the native dialog lifecycle; Playwright covers modality.
  dialog.showModal = () => { dialog.open = true; };
  dialog.close = () => {
    dialog.open = false;
    dialog.dispatchEvent(new Event('close'));
  };
}

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
  vi.doUnmock('$app/navigation');
  vi.doUnmock('$app/state');
  vi.doUnmock('$lib/auth.svelte');
  vi.doUnmock('$lib/api/repos');
  vi.doUnmock('$lib/api/settings');
  vi.doUnmock('$lib/api/labels');
});

describe('repository settings page', () => {
  it('shows only general settings and patches only changed identity fields', async () => {
    const view = await loadPage();
    await view.findByRole('heading', { name: 'General settings' });
    expect(view.getByDisplayValue('demo')).toBeTruthy();
    expect(view.queryByRole('heading', { name: 'Danger zone' })).toBeNull();
    expect(view.queryByRole('heading', { name: 'Milestones' })).toBeNull();
    expect(view.queryByText('Provisioning')).toBeNull();
    expect(view.queryByRole('heading', { name: 'Collaborators' })).toBeNull();
    expect(listLabelsMock).not.toHaveBeenCalled();
    const description = view.getByLabelText('Description');
    await fireEvent.input(description, { target: { value: 'An updated description' } });
    updateSettingsMock.mockResolvedValueOnce({
      ...settings,
      repository: { ...settings.repository, description: 'An updated description' },
    });
    await fireEvent.click(view.getByRole('button', { name: 'Save general settings' }));
    expect(await view.findByText('Changes saved.')).toBeTruthy();
    expect(updateSettingsMock).toHaveBeenCalledWith(repositoryId, { description: 'An updated description' });
  });

  it('renders repository-specific controls and saves visibility on the repository route', async () => {
    const view = await loadPage('repository');
    await view.findByRole('heading', { name: 'Repository settings' });
    expect(view.getByRole('heading', { name: 'Danger zone' })).toBeTruthy();
    expect(view.queryByLabelText('Description')).toBeNull();
    expect(listLabelsMock).not.toHaveBeenCalled();
    expect(view.getByRole('link', { name: 'Manage branches' }).getAttribute('href')).toBe('/alice/demo/branches');
    const visibility = view.getByLabelText('Visibility', { exact: true });
    await fireEvent.change(visibility, { target: { value: 'public' } });
    updateSettingsMock.mockResolvedValueOnce({
      ...settings,
      repository: { ...settings.repository, visibility: 'public' },
    });
    await fireEvent.click(view.getByRole('button', { name: 'Save visibility and features' }));
    expect(await view.findByText('Changes saved.')).toBeTruthy();
    expect(updateSettingsMock).toHaveBeenCalledWith(repositoryId, { visibility: 'public' });
  });

  it('does not show any configuration controls when the API denies repository administration', async () => {
    settingsMock.mockRejectedValueOnce(new Error('Repository administrator required'));
    const view = await loadPage('repository');
    expect(await view.findByRole('heading', { name: 'Repository settings unavailable' })).toBeTruthy();
    expect(view.getByRole('alert').textContent).toContain('Repository administrator required');
    expect(view.queryByLabelText('Visibility')).toBeNull();
    expect(view.queryByRole('button', { name: 'Delete repository' })).toBeNull();
    expect(listLabelsMock).not.toHaveBeenCalled();
  });

  it('preserves collaborator add, role changes and removal on the access route', async () => {
    const carol = { id: '550e8400-e29b-41d4-a716-446655440099', username: 'carol' };
    searchUsersMock.mockResolvedValueOnce([carol]);
    const view = await loadPage('access');
    await view.findByRole('heading', { name: 'Access management' });
    await fireEvent.input(view.getByLabelText('Search registered users'), { target: { value: 'carol' } });
    await fireEvent.click(view.getByRole('button', { name: 'Search users' }));
    const row = await view.findByText('carol');
    await fireEvent.click(within(row.closest('li') as HTMLLIElement).getByRole('button', { name: /Add/ }));
    expect(addCollaboratorMock).toHaveBeenCalledWith(repositoryId, carol.id, 'read');
    await vi.waitFor(() => expect(view.queryByText('carol')).toBeNull());
    const bob = view.getByRole('row', { name: /bob/ });
    const role = within(bob).getByRole('combobox');
    settingsMock.mockResolvedValueOnce({
      ...settings,
      collaborators: [{ ...bobCollaborator, role: 'admin' }],
    });
    await fireEvent.change(role, { target: { value: 'admin' } });
    expect(updateCollaboratorMock).toHaveBeenCalledWith(repositoryId, bobCollaborator.user_id, 'admin');
    await vi.waitFor(() => expect((role as HTMLSelectElement).disabled).toBe(false));
    await fireEvent.click(within(bob).getByRole('button', { name: 'Remove' }));
    expect(removeCollaboratorMock).toHaveBeenCalledWith(repositoryId, bobCollaborator.user_id);
  });

  it('creates, edits, and deletes a label', async () => {
    const view = await loadPage('labels');
    const section = await view.findByRole('region', { name: 'Repository labels' });
    await within(section).findByText('bug');
    stubNativeConfirmation(view);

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
    const confirmation = await view.findByRole('dialog', { name: 'Delete label' });
    expect(deleteLabelMock).not.toHaveBeenCalled();
    await fireEvent.submit(within(confirmation).getByRole('button', { name: 'Delete label' }).closest('form') as HTMLFormElement);
    await vi.waitFor(() =>
      expect(deleteLabelMock).toHaveBeenCalledWith(repositoryId, labelId),
    );
  });

  it('requires the exact repository name before deletion', async () => {
    const view = await loadPage('repository');
    await view.findByRole('heading', { name: 'Repository settings' });
    stubNativeConfirmation(view);
    await fireEvent.click(view.getByRole('button', { name: 'Delete repository' }));
    const dialog = await view.findByRole('dialog');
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
    const view = await loadPage('repository');
    await view.findByRole('heading', { name: 'Repository settings' });
    stubNativeConfirmation(view);
    await fireEvent.click(view.getByRole('button', { name: 'Archive' }));
    const dialog = await view.findByRole('dialog');
    expect(within(dialog).getByText(/remain readable/i)).toBeTruthy();
    await fireEvent.click(within(dialog).getByRole('button', { name: 'Archive' }));
    expect(archiveMock).toHaveBeenCalledWith(repositoryId);
  });

  it('transfers ownership to a searched user', async () => {
    searchUsersMock.mockResolvedValueOnce([
      { id: '550e8400-e29b-41d4-a716-446655440099', username: 'carol' },
    ]);
    const view = await loadPage('repository');
    await view.findByRole('heading', { name: 'Repository settings' });
    stubNativeConfirmation(view);
    await fireEvent.click(view.getByRole('button', { name: 'Transfer' }));
    const dialog = await view.findByRole('dialog');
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
