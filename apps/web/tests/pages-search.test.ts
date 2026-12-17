import { cleanup, fireEvent, render } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { z } from 'zod';
import { RequestStatusError } from '../src/lib/api/request';

const repository = {
  id: '00000000-0000-4000-8000-000000000001',
  project_id: '00000000-0000-4000-8000-000000000002',
  owner: 'alice',
  slug: 'api-service',
  description: 'Public API service',
  visibility: 'public',
  archived: false,
  issues_enabled: true,
  pulls_enabled: true,
  provisioning_state: 'active',
  lore_remote_name: 'alice/api-service',
  lore_remote_url: null,
  created_at: '2026-01-01T00:00:00Z',
};

const fetchSearchMock = vi.fn();
const fetchWorkSearchMock = vi.fn();
const goto = vi.fn();
const pageState = { url: new URL('https://sourcelab.example/search') };

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
  vi.doUnmock('$app/navigation');
  vi.doUnmock('$app/state');
  vi.doUnmock('$lib/api/search');
});

const loadPage = async (search = '?q=api') => {
  pageState.url = new URL(`https://sourcelab.example/search${search}`);
  vi.doMock('$app/navigation', () => ({ goto }));
  vi.doMock('$app/state', () => ({
    page: pageState,
  }));
  vi.doMock('$lib/api/search', () => ({
    fetchRepositorySearch: fetchSearchMock,
    fetchWorkSearch: fetchWorkSearchMock,
    repositorySearchQuerySchema: z.string().trim().min(1).max(100),
  }));

  const { default: SearchPage } = await import(
    '../src/routes/search/+page.svelte'
  );
  return render(SearchPage);
};

describe('search page', () => {
  it('loads and renders matching repositories with links', async () => {
    fetchSearchMock.mockResolvedValue([repository]);

    const view = await loadPage('?q=API');

    const link = await view.findByRole('link', {
      name: /alice\/api-service/,
    });
    expect(link.getAttribute('href')).toBe('/alice/api-service');
    expect(view.getByText('Public API service')).toBeTruthy();
    expect(view.getByText('1 repository found')).toBeTruthy();
    expect(fetchSearchMock).toHaveBeenCalledWith({ q: 'API' });
  });

  it('renders an empty state when nothing matches', async () => {
    fetchSearchMock.mockResolvedValue([]);

    const view = await loadPage('?q=absent');

    expect(await view.findByText('No repositories found')).toBeTruthy();
    expect(view.getByText(/No repositories match/)).toBeTruthy();
  });

  it('renders an error state when the request fails', async () => {
    fetchSearchMock.mockRejectedValue(new Error('Search unavailable'));

    const view = await loadPage('?q=api');

    const alert = await view.findByRole('alert');
    expect(alert.textContent).toContain('Search unavailable');
  });

  it('shows an idle hint and does not fetch for a blank query', async () => {
    const view = await loadPage('');

    expect(
      await view.findByText('Enter a search term to find repositories.'),
    ).toBeTruthy();
    expect(fetchSearchMock).not.toHaveBeenCalled();
  });

  it('navigates to the encoded search URL on submit', async () => {
    fetchSearchMock.mockResolvedValue([repository]);
    const view = await loadPage('');

    await fireEvent.input(view.getByRole('searchbox'), {
      target: { value: ' payment api ' },
    });
    await fireEvent.submit(view.getByRole('search'));

    expect(goto).toHaveBeenCalledWith('/search?q=payment%20api');
  });
});

describe('global work search', () => {
  it('renders a scoped issue page, canonical result link and URL-backed pagination', async () => {
    const id = '00000000-0000-4000-8000-000000000003';
    const href = `/alice/api-service/issues/${id}`;
    fetchWorkSearchMock.mockResolvedValue({
      items: [{ id, href, title: 'Old issue', repository: 'alice/api-service', number: 27, state: 'open' }],
      total: 30, page: 2, per_page: 20, total_pages: 2,
    });
    const view = await loadPage('?q=payment%20api&kind=issue&page=2');
    expect((await view.findByRole('link', { name: 'Old issue' })).getAttribute('href')).toBe(href);
    expect(view.getByText('alice/api-service · #27')).toBeTruthy();
    expect(view.getByText('30 issues found')).toBeTruthy();
    const scope = view.getByRole('navigation', { name: 'Search result type' });
    expect(scope.querySelector('[aria-current="page"]')?.textContent).toBe('Issues');
    expect(view.getByRole('link', { name: 'Pull requests', exact: true }).getAttribute('href')).toBe('/search?q=payment%20api&kind=pull');
    expect(view.getByRole('link', { name: 'Page 1', exact: true }).getAttribute('href')).toBe('/search?q=payment%20api&kind=issue');
    expect(fetchWorkSearchMock).toHaveBeenCalledWith('issue', 'payment api', 2, expect.any(AbortSignal));
    expect(fetchSearchMock).not.toHaveBeenCalled();
  });

  it('preserves the pull query in the sign-in return URL', async () => {
    fetchWorkSearchMock.mockRejectedValue(new RequestStatusError('Sign in to search pull requests', 401));
    const view = await loadPage('?q=review&kind=pull&page=2');
    const link = await view.findByRole('link', { name: 'Sign in', exact: true });
    expect(link.getAttribute('href')).toBe('/sign-in?return_to=%2Fsearch%3Fq%3Dreview%26kind%3Dpull%26page%3D2');
  });

  it('keeps the first page reachable if a saved page is now out of range', async () => {
    fetchWorkSearchMock.mockResolvedValue({ items: [], total: 1, page: 8, per_page: 20, total_pages: 1 });
    const view = await loadPage('?q=review&kind=issue&page=8');
    const link = await view.findByRole('link', { name: 'Go to the first page' });
    expect(link.getAttribute('href')).toBe('/search?q=review&kind=issue');
  });
});
