import { fireEvent, render, screen, within } from '@testing-library/svelte';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type {
  PullDiscussionEvent,
  PullDiscussionPage,
} from '../src/lib/api/work';
import PullDiscussion from '../src/lib/dashboard/PullDiscussion.svelte';

const { fetchPullDiscussion, postPullDiscussion } = vi.hoisted(() => ({
  fetchPullDiscussion: vi.fn(),
  postPullDiscussion: vi.fn(),
}));
vi.mock('../src/lib/api/work', () => ({
  fetchPullDiscussion,
  postPullDiscussion,
}));

const comment: PullDiscussionEvent = {
  id: 'comment-1',
  kind: 'comment',
  verdict: 'comment',
  author_id: 'author-1',
  author: 'river',
  body: '**Verified** in the official Lore client.',
  occurred_at: '2026-12-07T12:00:00Z',
};

function result(
  overrides: Partial<PullDiscussionPage> = {},
): PullDiscussionPage {
  return {
    items: [],
    next_offset: null,
    can_comment: true,
    can_review: true,
    summary: { approved: 0, changes_requested: 0 },
    ...overrides,
  };
}

beforeEach(() => {
  vi.resetAllMocks();
});

describe('pull request discussion', () => {
  it('renders real decisions, safe Markdown comments and chronological pagination', async () => {
    fetchPullDiscussion
      .mockResolvedValueOnce(result({ items: [comment], next_offset: 20 }))
      .mockResolvedValueOnce(
        result({
          items: [{ ...comment, id: 'comment-2', body: 'Second comment' }],
        }),
      );
    render(PullDiscussion, { pullId: 'pull-1' });
    const message = await screen.findByText('Verified');
    expect(message.tagName).toBe('STRONG');
    await fireEvent.click(
      screen.getByRole('button', { name: 'Load more discussion' }),
    );
    await screen.findByText('Second comment');
    const list = screen.getByRole('list', { name: 'Conversation' });
    const entries = within(list).getAllByRole('listitem');
    expect(entries[0]?.textContent).toContain('Verified');
    expect(entries[1]?.textContent).toContain('Second comment');
    expect(fetchPullDiscussion).toHaveBeenNthCalledWith(2, 'pull-1', 20, undefined);
  });

  it('uses the scoped public discussion without rendering a comment form or review actions', async () => {
    fetchPullDiscussion.mockResolvedValueOnce(result({ items: [comment], can_comment: false, can_review: false }));
    render(PullDiscussion, { pullId: 'pull-1', publicRepoId: 'repo-1' });
    expect((await screen.findByText('Verified')).tagName).toBe('STRONG');
    expect(fetchPullDiscussion).toHaveBeenCalledWith('pull-1', 0, 'repo-1');
    expect(screen.queryByRole('textbox')).toBeNull();
    expect(screen.queryByRole('button', { name: 'Approve' })).toBeNull();
    expect(screen.queryByRole('button', { name: 'Request changes' })).toBeNull();
  });

  it('does not render review controls to a commenter without permission', async () => {
    fetchPullDiscussion.mockResolvedValueOnce(result({ can_review: false }));
    render(PullDiscussion, { pullId: 'pull-1' });
    await screen.findByRole('textbox', { name: 'Write a comment' });
    expect(screen.queryByRole('button', { name: 'Approve' })).toBeNull();
    expect(
      screen.queryByRole('button', { name: 'Request changes' }),
    ).toBeNull();
  });

  it('keeps a copyable draft but no submission actions when permissions change during preview', async () => {
    fetchPullDiscussion
      .mockResolvedValueOnce(result())
      .mockResolvedValueOnce(result({ can_comment: false, can_review: false }));
    const view = render(PullDiscussion, { pullId: 'pull-1', refreshToken: 0 });
    const editor = await screen.findByRole('textbox');
    await fireEvent.input(editor, { target: { value: '**Unsaved** draft' } });
    await fireEvent.click(screen.getByRole('button', { name: 'Preview' }));
    await view.rerender({ pullId: 'pull-1', refreshToken: 1 });
    const draft = await screen.findByRole<HTMLTextAreaElement>('textbox', {
      name: 'Unsent Markdown draft',
    });
    expect(draft.value).toBe('**Unsaved** draft');
    expect(draft.readOnly).toBe(true);
    expect(screen.queryByRole('button', { name: /Comment|Approve|Request changes|Preview/ })).toBeNull();
    expect(postPullDiscussion).not.toHaveBeenCalled();
  });

  it('previews Markdown, posts the comment and keeps submitted content visible', async () => {
    fetchPullDiscussion.mockResolvedValue(result());
    postPullDiscussion.mockResolvedValue({
      ...comment,
      body: '**Checked** on desktop.',
    });
    render(PullDiscussion, { pullId: 'pull-1' });
    const editor = await screen.findByRole('textbox', {
      name: 'Write a comment or review',
    });
    await fireEvent.input(editor, {
      target: { value: '**Checked** on desktop.' },
    });
    await fireEvent.click(screen.getByRole('button', { name: 'Preview' }));
    expect(
      within(
        screen.getByRole('region', { name: 'Markdown preview' }),
      ).getByText('Checked').tagName,
    ).toBe('STRONG');
    const button = screen.getByRole<HTMLButtonElement>('button', {
      name: /^Comment$/,
    });
    await fireEvent.click(button);
    await screen.findByText('Comment posted.');
    expect(postPullDiscussion).toHaveBeenCalledWith('pull-1', {
      kind: 'comment',
      body: '**Checked** on desktop.',
      verdict: 'comment',
    });
    expect(
      within(
        screen.getByRole('list', { name: 'Your recent submissions' }),
      ).getByText('Checked').tagName,
    ).toBe('STRONG');
  });

  it('submits a review decision with an optional body and refreshes server counts', async () => {
    fetchPullDiscussion
      .mockResolvedValueOnce(result())
      .mockResolvedValueOnce(
        result({ summary: { approved: 1, changes_requested: 0 } }),
      );
    postPullDiscussion.mockResolvedValue({
      ...comment,
      kind: 'review',
      verdict: 'approve',
      body: '',
    });
    render(PullDiscussion, { pullId: 'pull-1' });
    const approve = await screen.findByRole<HTMLButtonElement>('button', {
      name: 'Approve',
    });
    await fireEvent.click(approve);
    await screen.findByText('1 approved');
    expect(postPullDiscussion).toHaveBeenCalledWith('pull-1', {
      kind: 'review',
      body: '',
      verdict: 'approve',
    });
  });

  it('offers retry and keeps a failed submission draft intact', async () => {
    fetchPullDiscussion
      .mockRejectedValueOnce(new Error('offline'))
      .mockResolvedValueOnce(result());
    postPullDiscussion.mockRejectedValueOnce(
      new Error('Unable to save the review.'),
    );
    render(PullDiscussion, { pullId: 'pull-1' });
    await screen.findByRole('alert');
    await fireEvent.click(screen.getByRole('button', { name: 'Retry' }));
    const editor = await screen.findByRole<HTMLTextAreaElement>('textbox', {
      name: 'Write a comment or review',
    });
    await fireEvent.input(editor, {
      target: { value: 'Please update the tests.' },
    });
    const changes = screen.getByRole<HTMLButtonElement>('button', {
      name: 'Request changes',
    });
    await fireEvent.click(changes);
    expect(await screen.findByText('Unable to save the review.')).toBeTruthy();
    expect(editor.value).toBe('Please update the tests.');
  });
});
