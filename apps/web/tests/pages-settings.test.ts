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

const loadPage = async () => {
  vi.doMock('$app/navigation', () => ({ goto: vi.fn() }));
  vi.doMock('$app/state', () => ({
    page: { params: { username: 'alice', reponame: 'demo' } },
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
    searchUsers: vi.fn().mockResolvedValue([]),
    addCollaborator: vi.fn(),
    updateCollaborator: vi.fn(),
    removeCollaborator: vi.fn(),
    archiveRepository: archiveMock,
    unarchiveRepository: vi.fn(),
    transferRepository: vi.fn(),
    deleteRepository: deleteMock,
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
});

describe('repository settings page', () => {
  it('renders general, access, storage, and danger sections', async () => {
    const view = await loadPage();
    expect(await view.findByRole('heading', { name: 'Repository settings' })).toBeTruthy();
    expect(view.getByRole('heading', { name: 'General' })).toBeTruthy();
    expect(view.getByRole('heading', { name: 'Access management' })).toBeTruthy();
    expect(view.getByRole('heading', { name: 'Storage' })).toBeTruthy();
    expect(view.getByRole('heading', { name: 'Danger zone' })).toBeTruthy();
    expect(view.getByDisplayValue('demo')).toBeTruthy();
    expect(view.getByDisplayValue('A demo repository')).toBeTruthy();
    expect(view.getByText('bob')).toBeTruthy();
    expect(view.getByText('2.0 KB')).toBeTruthy();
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
});
