import { cleanup, fireEvent, render, waitFor } from '@testing-library/svelte';
import { afterEach, expect, it, vi } from 'vitest';
import TeamProjectBoard from '../src/lib/dashboard/TeamProjectBoard.svelte';
import { refreshInstanceInfo } from '../src/lib/instance-info.svelte';

vi.mock('$lib/auth.svelte', () => ({
  authState: { user: { id: 'board-owner' } },
}));

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

it('shows permitted cards while instance mode is unknown or read-only and restores edits only for owners', async () => {
  const id = '00000000-0000-4000-8000-000000000012';
  let readOnly: boolean | undefined;
  let owner = true;
  const writes: string[] = [];
  vi.stubGlobal('fetch', async (url: string, init?: RequestInit) => {
    if (url === '/api/v1/instance') {
      if (readOnly === undefined) return new Response(null, { status: 503 });
      return Response.json({
        name: 'SourceLab',
        allow_public_registration: true,
        default_repository_visibility: 'private',
        read_only: readOnly,
      });
    }
    if (url !== '/api/v1/teams/team/project-board')
      throw new Error(`Unexpected request ${url}`);
    if (init?.method === 'PATCH') writes.push(String(init.body));
    return Response.json({
      revision: 2,
      can_edit: owner,
      limit: 100,
      unavailable: owner ? 1 : 0,
      cards: [
        {
          issue_id: id,
          title: 'Track changes',
          state: 'open',
          lane: 'done',
          position: 1,
          repository_owner: 'river',
          repository_slug: 'example',
        },
      ],
    });
  });
  const mount = () => render(TeamProjectBoard, { props: { teamId: 'team' } });
  let board = mount();
  const readView = async () => {
    expect(
      (await board.findByRole('link', { name: 'Track changes' })).getAttribute(
        'href',
      ),
    ).toBe(`/river/example/issues/${id}`);
    expect(board.getByRole('region', { name: /^Done/ }).textContent).toContain(
      'Open issue',
    );
    expect(board.queryByRole('searchbox')).toBeNull();
    expect(
      board.queryByRole('combobox', { name: 'Move Track changes to column' }),
    ).toBeNull();
    expect(board.queryAllByRole('button', { name: /^Remove/ })).toHaveLength(0);
  };
  await readView();
  await refreshInstanceInfo();
  const retry = await board.findByRole('button', {
    name: 'Retry instance policy',
  });
  await readView();
  readOnly = true;
  await fireEvent.click(retry);
  await board.findByText(/This instance is read-only/);
  await readView();
  expect(board.getByText('2 of 100 cards used.')).toBeTruthy();
  expect(writes).toEqual([]);
  readOnly = false;
  await refreshInstanceInfo();
  await waitFor(() => expect(board.getByRole('searchbox')).toBeTruthy());
  expect(
    board.getByRole('combobox', { name: 'Move Track changes to column' }),
  ).toBeTruthy();
  expect(
    board.getByRole('button', { name: 'Remove unavailable cards' }),
  ).toBeTruthy();
  cleanup();
  owner = false;
  board = mount();
  await readView();
  expect(board.queryByText(/cards used/)).toBeNull();
  expect(writes).toEqual([]);
});
