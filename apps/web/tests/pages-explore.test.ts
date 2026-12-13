import { cleanup, fireEvent, render, waitFor } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';

const repository = {
  id: '11111111-1111-4111-8111-111111111111',
  project_id: '22222222-2222-4222-8222-222222222222',
  owner: 'alice',
  slug: 'source-lab',
  description: 'The SourceLab forge application',
  visibility: 'private',
  archived: false,
  issues_enabled: true,
  pulls_enabled: true,
  provisioning_state: 'active',
  lore_remote_name: 'source-lab',
  lore_remote_url: null,
  created_at: '2026-07-23T12:00:00Z',
};

const secondRepository = {
  ...repository,
  id: '33333333-3333-4333-8333-333333333333',
  slug: 'lore-notes',
  description: 'Field notes for Lore adapters',
  visibility: 'public',
};

const bobRepository = {
  ...repository,
  id: '44444444-4444-4444-8444-444444444444',
  owner: 'bob',
  slug: 'bob-tools',
  description: 'Utilities for Bob',
  visibility: 'public',
};

interface ExploreFixture {
  readonly authState: {
    readonly status: 'loading' | 'authenticated' | 'anonymous';
    readonly isAuthenticated: boolean;
  };
  readonly repos?: () => Promise<readonly (typeof repository)[]>;
  readonly owner?: string;
}

let currentFixture: ExploreFixture = {
  authState: { status: 'loading', isAuthenticated: false },
};

const goto = vi.fn(() => Promise.resolve());
const fetchUserRepos = vi.fn(
  () => currentFixture.repos?.() ?? Promise.resolve([]),
);
const pageState = { url: new URL('http://localhost/explore') };

vi.doMock('$app/navigation', () => ({ goto }));
vi.doMock("$lib/instance-info.svelte", () => ({ instanceInfo: { ready: true, name: "SourceLab", landingMode: "sign_in", canCreateRepository: true } }));
vi.doMock('$app/state', () => ({ page: pageState }));
vi.doMock('$lib/auth.svelte', () => ({
  authState: {
    get status() {
      return currentFixture.authState.status;
    },
    get isAuthenticated() {
      return currentFixture.authState.isAuthenticated;
    },
  },
  initialiseAuth: vi.fn(),
}));
vi.doMock('$lib/api/repos', () => ({ fetchUserRepos }));

const exploreImport = import('../src/routes/explore/+page.svelte');

const importExplore = async (fixture: ExploreFixture) => {
  currentFixture = fixture;
  pageState.url = new URL(
    fixture.owner === undefined
      ? '/explore'
      : `/explore?owner=${encodeURIComponent(fixture.owner)}`,
    'http://localhost',
  );
  goto.mockClear();
  fetchUserRepos.mockClear();
  const { default: ExplorePage } = await exploreImport;
  return { ExplorePage };
};

afterEach(() => {
  cleanup();
  vi.doUnmock('$app/navigation');
  vi.doUnmock('$app/state');
  vi.doUnmock('$lib/auth.svelte');
  vi.doUnmock('$lib/api/repos');
});

describe('explore page', () => {
  it('shows a loading state while authentication is loading', async () => {
    const { ExplorePage } = await importExplore({
      authState: { status: 'loading', isAuthenticated: false },
    });

    const view = render(ExplorePage);

    expect(view.getByText('Loading your repositories…')).toBeTruthy();
    expect(fetchUserRepos).not.toHaveBeenCalled();
  });

  it('redirects anonymous users to sign-in', async () => {
    const { ExplorePage } = await importExplore({
      authState: { status: 'anonymous', isAuthenticated: false },
    });

    render(ExplorePage);

    await waitFor(() =>
      expect(goto).toHaveBeenCalledWith('/sign-in', { replaceState: true }),
    );
  });

  it('renders every repository from the API with deep links', async () => {
    const { ExplorePage } = await importExplore({
      authState: { status: 'authenticated', isAuthenticated: true },
      repos: () => Promise.resolve([repository, secondRepository]),
    });

    const view = render(ExplorePage);

    const firstLink = await view.findByRole('link', { name: /source-lab/ });
    expect(firstLink.getAttribute('href')).toBe('/alice/source-lab');
    expect(
      view.getByRole('link', { name: /lore-notes/ }).getAttribute('href'),
    ).toBe('/alice/lore-notes');
    expect(view.getByText('The SourceLab forge application')).toBeTruthy();
    expect(view.getByText('Field notes for Lore adapters')).toBeTruthy();
    expect(fetchUserRepos).toHaveBeenCalledOnce();
  });

  it('filters repositories by name and reports an empty filter result', async () => {
    const { ExplorePage } = await importExplore({
      authState: { status: 'authenticated', isAuthenticated: true },
      repos: () => Promise.resolve([repository, secondRepository]),
    });

    const view = render(ExplorePage);
    await view.findByRole('link', { name: /source-lab/ });

    const filter = view.getByLabelText('Filter repositories');
    await fireEvent.input(filter, { target: { value: 'lore' } });

    expect(view.queryByRole('link', { name: /source-lab/ })).toBeNull();
    expect(view.getByRole('link', { name: /lore-notes/ })).toBeTruthy();

    await fireEvent.input(filter, { target: { value: 'no-such-repository' } });
    expect(view.getByRole('status').textContent).toContain(
      'No repositories match',
    );
  });

  it('pre-filters the list from the owner query parameter and stays editable', async () => {
    const { ExplorePage } = await importExplore({
      authState: { status: 'authenticated', isAuthenticated: true },
      repos: () =>
        Promise.resolve([repository, secondRepository, bobRepository]),
      owner: 'bob',
    });

    const view = render(ExplorePage);
    await view.findByRole('link', { name: /bob-tools/ });

    const filter = view.getByLabelText(
      'Filter repositories',
    ) as HTMLInputElement;
    expect(filter.value).toBe('bob');
    expect(view.queryByRole('link', { name: /source-lab/ })).toBeNull();
    expect(view.queryByRole('link', { name: /lore-notes/ })).toBeNull();

    await fireEvent.input(filter, { target: { value: 'source' } });
    expect(view.getByRole('link', { name: /source-lab/ })).toBeTruthy();
    expect(view.queryByRole('link', { name: /bob-tools/ })).toBeNull();

    await fireEvent.input(filter, { target: { value: '' } });
    expect(view.getByRole('link', { name: /bob-tools/ })).toBeTruthy();
    expect(view.getByRole('link', { name: /source-lab/ })).toBeTruthy();
  });

  it('shows an honest empty state and a create link', async () => {
    const { ExplorePage } = await importExplore({
      authState: { status: 'authenticated', isAuthenticated: true },
    });

    const view = render(ExplorePage);

    expect(await view.findByText('You do not have any repositories yet.')).toBeTruthy();
    expect(
      view.getByRole('link', { name: /create your first repository/i }).getAttribute('href'),
    ).toBe('/repositories/new');
  });

  it('shows a loading state while repositories are pending', async () => {
    const pending = (): Promise<never> => new Promise(() => undefined);
    const { ExplorePage } = await importExplore({
      authState: { status: 'authenticated', isAuthenticated: true },
      repos: pending,
    });

    const view = render(ExplorePage);

    expect(await view.findByText('Loading repositories…')).toBeTruthy();
  });

  it('shows an error and retries the repository request', async () => {
    const repos = vi
      .fn()
      .mockRejectedValueOnce(new Error('Repository request failed'))
      .mockResolvedValue([repository]);
    const { ExplorePage } = await importExplore({
      authState: { status: 'authenticated', isAuthenticated: true },
      repos,
    });

    const view = render(ExplorePage);

    expect(await view.findByRole('alert')).toBeTruthy();
    expect(view.getByText('Repository request failed')).toBeTruthy();

    await fireEvent.click(view.getByRole('button', { name: 'Retry' }));

    expect(
      await view.findByRole('link', { name: /source-lab/ }),
    ).toBeTruthy();
    expect(repos).toHaveBeenCalledTimes(2);
  });
});
