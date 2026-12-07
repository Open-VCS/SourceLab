import { fireEvent, render, screen, within } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import WorkSidebar from '../src/lib/dashboard/WorkSidebar.svelte';

describe('Your work navigation', () => {
  it('marks the current destination and shows real counts only', () => {
    render(WorkSidebar, {
      view: 'issues',
      collapsed: false,
      toggle: vi.fn(),
      counts: { issues: 12, pulls: 0 },
    });
    const navigation = within(
      screen.getByRole('navigation', { name: 'Your work' }),
    );
    const issueLink = navigation.getByRole('link', { name: 'Issues 12' });
    expect(issueLink.getAttribute('href')).toBe('/dashboard?view=issues');
    expect(issueLink.getAttribute('aria-current')).toBe('page');
    expect(
      navigation
        .getByRole('link', { name: 'Pull requests' })
        .getAttribute('aria-current'),
    ).toBeNull();
    expect(
      navigation.getByRole('link', { name: 'Milestones' }).getAttribute('href'),
    ).toBe('/dashboard/directory?view=milestones');
  });

  it('keeps links discoverable by name when collapsed and delegates toggling', async () => {
    const toggle = vi.fn();
    render(WorkSidebar, { view: 'home', collapsed: true, toggle, counts: {} });
    const button = screen.getByRole('button', { name: 'Expand sidebar' });
    await fireEvent.click(button);
    expect(toggle).toHaveBeenCalledOnce();
    expect(
      screen.getByRole('link', { name: 'Repositories' }).getAttribute('href'),
    ).toBe('/dashboard?view=repositories');
  });

  it('uses a real mobile disclosure and closes it when a destination is chosen', async () => {
    render(WorkSidebar, {
      view: 'home',
      collapsed: false,
      toggle: vi.fn(),
      counts: {},
    });
    const mobile = screen.getByRole('button', { name: 'Your work' });
    expect(mobile.getAttribute('aria-expanded')).toBe('false');
    await fireEvent.click(mobile);
    expect(mobile.getAttribute('aria-expanded')).toBe('true');
    const activity = screen.getByRole('link', { name: 'Activity' });
    activity.addEventListener('click', (event) => event.preventDefault(), {
      once: true,
    });
    await fireEvent.click(activity);
    expect(mobile.getAttribute('aria-expanded')).toBe('false');
  });
});
