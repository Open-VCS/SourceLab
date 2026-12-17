import { cleanup, fireEvent, render, within } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { getIssueFields, saveIssueFieldValue, type IssueFields, type IssueFieldValue } from '$lib/api/issue-fields';
import { RequestStatusError } from '$lib/api/request';
import IssueFieldPanel from '../src/routes/[username]/[reponame]/issues/[issue_id]/IssueFieldPanel.svelte';

vi.mock('$lib/api/issue-fields', async (original) => ({
  ...(await original<typeof import('$lib/api/issue-fields')>()),
  getIssueFields: vi.fn(),
  saveIssueFieldValue: vi.fn(),
}));

const props = {
  repositoryId: '97298fc9-af9b-4148-bbca-1776ec281116',
  issueId: 'b395e5af-9181-450d-8dfd-76bb23c267d7',
};
const count: IssueFieldValue = {
  definition: { id: '5e521704-f846-460d-864c-21a7241340a1', name: 'Reproductions', kind: 'integer', revision: 1, archived: false, choices: [] },
  revision: 1,
  value: 0,
};

afterEach(() => {
  cleanup();
  vi.resetAllMocks();
});

describe('Issue field details', () => {
  it('shows saved false, zero and an archived choice without offering read-only edits', async () => {
    const choice = { id: '2ad839b9-02d8-403f-9189-48c7505135c2', label: 'Windows', archived: true };
    vi.mocked(getIssueFields).mockResolvedValue({
      can_edit: false,
      restriction: 'This repository is archived.',
      fields: [count, {
        definition: { ...count.definition, id: '3a649d2c-d73a-472c-8ea2-29b6595e27fb', name: 'Verified', kind: 'boolean' },
        revision: 1, value: false,
      }, {
        definition: { ...count.definition, id: 'e270808b-5551-46bc-8004-01cf61652c6d', name: 'Platform', kind: 'select', choices: [choice] },
        revision: 1, value: choice.id,
      }],
    });
    const ui = render(IssueFieldPanel, { props });
    const region = within(await ui.findByRole('region', { name: 'Issue fields' }));
    expect(region.getByText('This repository is archived.')).toBeTruthy();
    expect(region.getByText('No')).toBeTruthy();
    expect(region.getByText('0')).toBeTruthy();
    expect(region.getByText('Windows (archived choice)')).toBeTruthy();
    expect(region.queryByRole('button', { name: /^Edit / })).toBeNull();
  });

  it('requires a fresh read after a stale edit without silently resubmitting it', async () => {
    const refresh = Promise.withResolvers<IssueFields>();
    vi.mocked(getIssueFields)
      .mockResolvedValueOnce({ can_edit: true, restriction: '', fields: [count] })
      .mockReturnValueOnce(refresh.promise);
    vi.mocked(saveIssueFieldValue).mockRejectedValueOnce(new RequestStatusError('This field changed. Reload before saving.', 409));
    const ui = render(IssueFieldPanel, { props });
    const region = within(await ui.findByRole('region', { name: 'Issue fields' }));
    await fireEvent.click(region.getByRole('button', { name: 'Edit Reproductions' }));
    const input = region.getByRole('spinbutton', { name: 'Reproductions' });
    expect(document.activeElement).toBe(input);
    await fireEvent.input(input, { target: { value: '2' } });
    await fireEvent.click(region.getByRole('button', { name: 'Save field' }));
    const reload = await region.findByRole('button', { name: 'Reload issue fields' });
    expect(region.getByText('This field changed. Reload before saving.')).toBeTruthy();
    expect(vi.mocked(saveIssueFieldValue).mock.calls).toEqual([[props.repositoryId, props.issueId, count, 2]]);
    expect(vi.mocked(getIssueFields)).toHaveBeenCalledTimes(1);
    await fireEvent.click(reload);
    expect(region.getByText('Reloading issue fields…')).toBeTruthy();
    expect(region.getByRole('button', { name: 'Edit Reproductions' }).hasAttribute('disabled')).toBe(true);
    refresh.resolve({ can_edit: true, restriction: '', fields: [{ ...count, revision: 2, value: 5 }] });
    expect(await region.findByText('5')).toBeTruthy();
    expect(vi.mocked(getIssueFields)).toHaveBeenCalledTimes(2);
    expect(vi.mocked(saveIssueFieldValue)).toHaveBeenCalledTimes(1);
  });
});
