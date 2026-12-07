import {
  cleanup,
  fireEvent,
  render,
  waitFor,
  within,
} from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';

import type { Milestone } from '$lib/api/labels';
import MilestonesPage from '../src/routes/[username]/[reponame]/milestones/+page.svelte';

const mocks = vi.hoisted(() => ({
  repository: vi.fn(),
  permissions: vi.fn(),
  list: vi.fn(),
  create: vi.fn(),
  update: vi.fn(),
  remove: vi.fn(),
}));

vi.mock('$app/state', () => ({
  page: { params: { username: 'alice', reponame: 'demo' } },
}));
vi.mock('$lib/auth.svelte', () => ({
  authState: { status: 'authenticated' },
  initialiseAuth: vi.fn(),
}));
vi.mock('$lib/repositories/workspace.svelte', () => ({
  useRepositoryWorkspace: () => ({
    repository: mocks.repository,
    permissions: mocks.permissions,
  }),
}));
vi.mock('$lib/api/labels', () => ({
  listRepositoryMilestones: mocks.list,
  createRepositoryMilestone: mocks.create,
  updateRepositoryMilestone: mocks.update,
  deleteRepositoryMilestone: mocks.remove,
}));

const repositoryId = '86b6eb3f-8912-40ec-ba1e-7225ae4f0add';
const first: Milestone = {
  id: '42aa82b7-0599-4cde-8033-27b3e7ea8188',
  repository_id: repositoryId,
  title: 'Past release',
  description: 'First release notes',
  due_date: '2020-01-01T00:00:00Z',
  state: 'open',
  created_at: '2019-01-01T00:00:00Z',
  closed_at: null,
  progress: { closed: 1, total: 2 },
};
const second: Milestone = {
  ...first,
  id: 'deceded5-1e02-4747-ab6a-4991b9b367a8',
  title: 'Future release',
  description: '',
  due_date: '2040-01-01T00:00:00Z',
  progress: { closed: 0, total: 0 },
};
const closed: Milestone = {
  ...first,
  id: '8d688577-8fdf-4a53-8706-4fabc5c1503f',
  title: 'Archived release',
  state: 'closed',
  closed_at: '2020-03-01T00:00:00Z',
};

async function loadPage({
  canWrite = true,
  canAdmin = true,
  issuesEnabled = true,
} = {}) {
  const created = {
    ...second,
    id: 'ab660d13-cc84-44bf-8d12-c94610a42645',
    title: 'Release 3',
  };
  let items = [second, first, closed];
  const list = mocks.list.mockImplementation(async () => items);
  const create = mocks.create.mockImplementation(async () => {
    items = [...items, created];
    return created;
  });
  const update = mocks.update.mockImplementation(
    async (
      _repo: string,
      id: string,
      input: Pick<Milestone, 'title' | 'description' | 'due_date' | 'state'>,
    ) => {
      const match = items.find((item) => item.id === id);
      if (!match) throw new Error('Unknown milestone');
      const changed = { ...match, ...input };
      items = items.map((item) => (item.id === id ? changed : item));
      return changed;
    },
  );
  const remove = mocks.remove.mockImplementation(
    async (_repo: string, id: string) => {
      items = items.filter((item) => item.id !== id);
    },
  );
  mocks.repository.mockResolvedValue({
    id: repositoryId,
    issues_enabled: issuesEnabled,
  });
  mocks.permissions.mockResolvedValue({
    can_write: canWrite,
    can_admin: canAdmin,
    archived: false,
  });
  const view = render(MilestonesPage);
  // jsdom lacks native modal methods; Playwright covers actual modality.
  const dialog = view.container.querySelector('dialog');
  if (!dialog) throw new Error('Missing milestone dialog');
  dialog.showModal = () => {
    dialog.open = true;
  };
  dialog.close = () => {
    dialog.open = false;
  };
  return { view, dialog, list, create, update, remove };
}

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

describe('repository Milestones', () => {
  it('starts with Open, shows true issue progress, sorts by due date and searches by name', async () => {
    const { view } = await loadPage();
    const past = await view.findByRole('link', { name: first.title });
    expect(past.getAttribute('href')).toBe(
      `/alice/demo/issues?state=all&milestone=${first.id}`,
    );
    expect(
      view.getByRole('button', { name: 'Open 2' }).getAttribute('aria-pressed'),
    ).toBe('true');
    expect(view.getByRole('button', { name: 'Closed 1' })).toBeTruthy();
    expect(view.getByRole('button', { name: 'All 3' })).toBeTruthy();
    expect(view.getByText('Expired')).toBeTruthy();
    expect(view.getByText('1 of 2 issues closed')).toBeTruthy();
    expect(view.getAllByRole('link').map((link) => link.textContent)).toEqual([
      first.title,
      second.title,
    ]);
    await fireEvent.change(
      view.getByRole('combobox', { name: 'Sort milestones' }),
      { target: { value: 'due-desc' } },
    );
    expect(view.getAllByRole('link').map((link) => link.textContent)).toEqual([
      second.title,
      first.title,
    ]);
    await fireEvent.click(view.getByRole('button', { name: 'All 3' }));
    await fireEvent.input(view.getByRole('searchbox'), {
      target: { value: ' Archived ' },
    });
    expect(view.getByRole('link', { name: closed.title })).toBeTruthy();
    expect(view.queryByRole('link', { name: first.title })).toBeNull();
  });

  it('creates, edits, closes and deletes via permissions-backed controls', async () => {
    const { view, dialog, create, update, remove } = await loadPage();
    await view.findByRole('link', { name: first.title });
    await fireEvent.click(
      await view.findByRole('button', { name: 'New milestone' }),
    );
    await waitFor(() => expect(dialog.open).toBe(true));
    await fireEvent.input(within(dialog).getByLabelText('Title'), {
      target: { value: 'Release 3' },
    });
    const form = dialog.querySelector('form');
    if (!form) throw new Error('Missing milestone form');
    await fireEvent.submit(form);
    await waitFor(() =>
      expect(create).toHaveBeenCalledWith(repositoryId, {
        title: 'Release 3',
        description: '',
        due_date: null,
      }),
    );
    await view.findByRole('link', { name: 'Release 3' });
    const pastRow = view.getByRole('link', { name: first.title }).closest('li');
    if (!pastRow) throw new Error('Missing milestone row');
    const menu = pastRow.querySelector('details');
    if (!menu) throw new Error('Missing row actions');
    menu.open = true;
    await fireEvent.click(
      within(pastRow).getByRole('button', { name: 'Edit milestone' }),
    );
    await waitFor(() => expect(dialog.open).toBe(true));
    await fireEvent.input(within(dialog).getByLabelText('Title'), {
      target: { value: 'Updated release' },
    });
    await fireEvent.submit(form);
    await waitFor(() =>
      expect(update).toHaveBeenCalledWith(
        repositoryId,
        first.id,
        expect.objectContaining({
          title: 'Updated release',
          due_date: first.due_date,
          state: 'open',
        }),
      ),
    );
    await view.findByRole('link', { name: 'Updated release' });
    menu.open = true;
    await fireEvent.click(
      within(pastRow).getByRole('button', { name: 'Close milestone' }),
    );
    await waitFor(() =>
      expect(update).toHaveBeenCalledWith(
        repositoryId,
        first.id,
        expect.objectContaining({ state: 'closed' }),
      ),
    );
    await fireEvent.click(
      await view.findByRole('button', { name: 'Closed 2' }),
    );
    const moved = await view.findByRole('link', { name: 'Updated release' });
    const actions = moved.closest('li')?.querySelector('details');
    if (!actions) throw new Error('Missing closed milestone actions');
    actions.open = true;
    await fireEvent.click(
      within(actions).getByRole('button', { name: 'Delete milestone' }),
    );
    await waitFor(() => expect(dialog.open).toBe(true));
    expect(remove).not.toHaveBeenCalled();
    await fireEvent.submit(form);
    await waitFor(() =>
      expect(remove).toHaveBeenCalledWith(repositoryId, first.id),
    );
    await waitFor(() =>
      expect(view.queryByRole('link', { name: 'Updated release' })).toBeNull(),
    );
  });

  it('leaves viewers read-only and does not list milestones when Issues is off', async () => {
    const { view } = await loadPage({ canWrite: false, canAdmin: false });
    await view.findByRole('link', { name: first.title });
    expect(view.queryByRole('button', { name: 'New milestone' })).toBeNull();
    expect(view.queryByLabelText(`Actions for ${first.title}`)).toBeNull();
    cleanup();
    mocks.list.mockClear();
    const disabled = await loadPage({ issuesEnabled: false });
    expect(await disabled.view.findByText(/Issues are disabled/)).toBeTruthy();
    expect(disabled.list).not.toHaveBeenCalled();
  });
});
