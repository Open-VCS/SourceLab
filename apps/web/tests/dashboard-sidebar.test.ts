import { cleanup, fireEvent, render, waitFor } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';

import DashboardSidebar from '../src/lib/dashboard/DashboardSidebar.svelte';

const repository = {
  id: '11111111-1111-4111-8111-111111111111',
  project_id: '22222222-2222-4222-8222-222222222222',
  owner: 'alice',
  slug: 'source-lab',
  description: '',
  visibility: 'private',
  archived: false,
  issues_enabled: true,
  pulls_enabled: true,
  provisioning_state: 'active',
  lore_remote_name: 'source-lab',
  lore_remote_url: null,
  created_at: '2026-07-23T12:00:00Z',
};

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  vi.doUnmock('$app/navigation');
  vi.doUnmock('$lib/api/repos');
  vi.doUnmock('$lib/auth.svelte');
});

describe('DashboardSidebar', () => {
  it('renders repository links when repositories are available', async () => {
    // Given an authenticated user with repositories.
    const view = render(DashboardSidebar, {
      repositories: [repository],
      username: 'alice',
    });

    // When the sidebar finishes rendering.
    await waitFor(() =>
      expect(
        view.getByRole('link', { name: /source-lab private/i }),
      ).toBeTruthy(),
    );

    // Then the repository link points to the owner's repository path.
    expect(
      view
        .getByRole('link', { name: /source-lab private/i })
        .getAttribute('href'),
    ).toBe('/alice/source-lab');
  });

  it('renders every repository entry in the populated state', async () => {
    const secondRepository = {
      ...repository,
      id: '33333333-3333-4333-8333-333333333333',
      slug: 'lore-notes',
      visibility: 'public',
    };
    const view = render(DashboardSidebar, {
      repositories: [repository, secondRepository],
      username: 'alice',
    });

    await waitFor(() =>
      expect(
        view.getByRole('link', { name: /lore-notes public/i }),
      ).toBeTruthy(),
    );

    expect(
      view
        .getByRole('link', { name: /lore-notes public/i })
        .getAttribute('href'),
    ).toBe('/alice/lore-notes');
  });

  it('uses each repository owner when building populated links', async () => {
    // Given a repository owned by someone other than the signed-in user.
    const otherRepository = {
      ...repository,
      owner: 'bob',
      slug: 'shared-lore',
    };
    const view = render(DashboardSidebar, {
      repositories: [otherRepository],
      username: 'alice',
    });

    // When the populated repository state is rendered.
    const link = await view.findByRole('link', {
      name: /shared-lore private/i,
    });

    // Then the repository link preserves its owner and slug.
    expect(link.getAttribute('href')).toBe('/bob/shared-lore');
  });

  it('filters the repository list from the search control', async () => {
    const secondRepository = {
      ...repository,
      id: '33333333-3333-4333-8333-333333333333',
      slug: 'lore-notes',
      visibility: 'public',
    };
    const view = render(DashboardSidebar, {
      repositories: [repository, secondRepository],
      username: 'alice',
    });

    const searchButton = view.getByRole('button', {
      name: 'Search repositories',
    });
    expect(searchButton.getAttribute('aria-expanded')).toBe('false');

    await fireEvent.click(searchButton);

    expect(searchButton.getAttribute('aria-expanded')).toBe('true');
    const filter = view.getByLabelText('Filter repositories');
    expect(document.activeElement).toBe(filter);

    await fireEvent.input(filter, { target: { value: 'lore' } });

    expect(view.queryByRole('link', { name: /source-lab/i })).toBeNull();
    expect(
      view.getByRole('link', { name: /lore-notes public/i }),
    ).toBeTruthy();

    await fireEvent.input(filter, { target: { value: 'nothing-matches' } });
    expect(view.getByRole('status').textContent).toContain(
      'No repositories match',
    );
  });

  it('links the primary navigation to real destinations', () => {
    const view = render(DashboardSidebar, {
      repositories: [repository],
      username: 'alice',
    });

    expect(view.getByRole('link', { name: 'Home' }).getAttribute('href')).toBe(
      '/dashboard',
    );
    expect(
      view.getByRole('link', { name: 'Repositories' }).getAttribute('href'),
    ).toBe('/explore');
    expect(
      view.getByRole('link', { name: 'Account settings' }).getAttribute('href'),
    ).toBe('/@me/preferences');
  });

  it('renders a loading indicator while repositories are being fetched', async () => {
    // Given repository loading is in progress.
    const view = render(DashboardSidebar, {
      repositories: [],
      username: 'alice',
      loading: true,
    });

    // When the loading state is rendered.
    await waitFor(() =>
      expect(view.getByText('Loading repositories…')).toBeTruthy(),
    );

    // Then the loading message is announced politely.
    expect(
      view.getByText('Loading repositories…').getAttribute('aria-live'),
    ).toBe('polite');
  });

  it('renders the fetch error message when repository loading fails', async () => {
    // Given repository loading failed.
    const view = render(DashboardSidebar, {
      repositories: [],
      username: 'alice',
      error: 'Unable to load repositories.',
    });

    // When the error state is rendered.
    await waitFor(() =>
      expect(view.getByRole('alert').textContent).toContain(
        'Unable to load repositories.',
      ),
    );

    // Then the error is exposed through the alert role.
    expect(view.getByRole('alert').textContent).toContain(
      'Unable to load repositories.',
    );
  });

  it('renders the empty state when the user has no repositories', async () => {
    // Given an authenticated user with no repositories.
    const view = render(DashboardSidebar, {
      repositories: [],
      username: 'alice',
    });

    // When the empty state is rendered.
    await waitFor(() =>
      expect(view.getByText('No repositories yet.')).toBeTruthy(),
    );

    // Then no repository link is displayed.
    expect(
      view.queryByRole('link', { name: /source-lab private/i }),
    ).toBeNull();
  });
});
