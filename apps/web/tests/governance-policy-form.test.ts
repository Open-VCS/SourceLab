import { cleanup, fireEvent, render, waitFor } from '@testing-library/svelte';
import { createRawSnippet } from 'svelte';
import { afterEach, expect, it, vi } from 'vitest';
import { refreshInstanceInfo } from '../src/lib/instance-info.svelte';
import GovernancePolicyForm from '../src/lib/components/GovernancePolicyForm.svelte';

vi.mock('$lib/auth.svelte', () => ({ authState: { isAdmin: false } }));

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

it('keeps inherited rules visible, blocks writes until verified and recovers after a failed policy read', async () => {
  const policy = { name: 'SourceLab', allow_public_registration: false, default_repository_visibility: 'private' };
  const fetchInfo = vi.fn()
    .mockResolvedValueOnce(new Response(null, { status: 503 }))
    .mockResolvedValueOnce(Response.json({ ...policy, read_only: true }))
    .mockResolvedValueOnce(Response.json({ ...policy, read_only: false }));
  vi.stubGlobal('fetch', fetchInfo);
  const onsave = vi.fn(async () => undefined);
  const children = createRawSnippet(() => ({
    render: () => '<div><strong>Effective minimum: 3.</strong><button type="button">Use inherited minimum</button></div>',
  }));
  const view = render(GovernancePolicyForm, { props: { children, saving: false, onsave } });
  const reset = view.getByRole('button', { name: 'Use inherited minimum' });
  const form = reset.closest('form');
  if (!form) throw new Error('Expected a settings form');
  const expectLocked = async () => {
    expect(view.getByText('Effective minimum: 3.')).toBeTruthy();
    expect(reset.matches(':disabled')).toBe(true);
    await fireEvent.submit(form);
    expect(onsave).not.toHaveBeenCalled();
  };

  await expectLocked();
  await refreshInstanceInfo();
  const retry = await view.findByRole('button', { name: 'Retry' });
  await expectLocked();
  await fireEvent.click(retry);
  await view.findByText(/while this instance is read-only/);
  await expectLocked();
  await refreshInstanceInfo();
  await waitFor(() => expect(reset.matches(':disabled')).toBe(false));
  await view.rerender({ saving: true });
  await expectLocked();
  await view.rerender({ saving: false });
  await fireEvent.submit(form);
  expect(onsave).toHaveBeenCalledTimes(1);
});
