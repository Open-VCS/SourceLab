import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { afterEach, expect, it, vi } from 'vitest';
import ProfileContributions from '$lib/components/ProfileContributions.svelte';
import { fetchProfileContributions, type ContributionPage } from '$lib/api/profile-contributions';

vi.mock('$lib/api/profile-contributions', () => ({
  fetchProfileContributions: vi.fn(),
}));

const load = vi.mocked(fetchProfileContributions);

function response(month: string): ContributionPage {
  return {
    from: '2025-12-11',
    through: '2026-12-10',
    days: [{ date: '2026-12-10', count: 3 }, { date: '2026-11-10', count: 1 }],
    month,
    items: month === '2026-12' ? [{
      id: 'web-1', kind: 'lore_revision', repository: 'alice/renderer', title: 'Update renderer',
      occurred_at: '2026-12-10T00:00:00Z', href: '/alice/renderer/commits?revision=abc',
    }] : [],
    has_more: false,
  };
}

afterEach(() => {
  cleanup();
  load.mockReset();
});

it('renders the real total rather than counting month details, and supports keyboard month selection', async () => {
  load.mockImplementation(async ({ month }) => response(month || '2026-12'));
  render(ProfileContributions, { username: 'alice' });
  const latest = await screen.findByRole('button', { name: /3 recorded contributions$/ });
  expect(screen.getByText(/recorded contributions in the last 365 days/).textContent).toContain('4');
  expect((await screen.findByRole('link', { name: 'Update renderer' })).getAttribute('href')).toContain('/alice/renderer/commits');
  expect(screen.getByRole('toolbar').querySelectorAll('button')).toHaveLength(365);
  expect(latest.tabIndex).toBe(0);
  latest.focus();
  await fireEvent.keyDown(latest, { key: 'Home' });
  await waitFor(() => expect(document.activeElement?.getAttribute('data-date')).toBe('2025-12-11'));
  const first = screen.getByRole('toolbar').querySelector<HTMLButtonElement>('[data-date="2025-12-11"]');
  if (!first) throw new Error('First day is missing');
  await fireEvent.click(first);
  expect(await screen.findByText('No recorded contributions in this month.')).toBeTruthy();
  expect(load.mock.calls.at(-1)?.[0]).toEqual(expect.objectContaining({
    username: 'alice', owner: false, month: '2025-12',
  }));
});

it('retries a failed owner request and aborts it on unmount', async () => {
  load.mockRejectedValueOnce(new Error('Unavailable'));
  load.mockImplementationOnce(() => new Promise(() => {}));
  const { unmount } = render(ProfileContributions, { username: 'alice', owner: true });
  expect((await screen.findByRole('alert')).textContent).toContain('Could not load contribution activity.');
  await fireEvent.click(screen.getByRole('button', { name: 'Retry contributions' }));
  await waitFor(() => expect(load).toHaveBeenCalledTimes(2));
  const request = load.mock.calls.at(-1)?.[0];
  if (!request) throw new Error('Retry request is missing');
  expect(request).toEqual(expect.objectContaining({ username: 'alice', owner: true, month: '' }));
  unmount();
  expect(request.signal.aborted).toBe(true);
});
