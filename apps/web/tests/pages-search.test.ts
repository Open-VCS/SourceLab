import { cleanup, fireEvent, render } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { z } from 'zod';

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
const goto = vi.fn();
const pageState = { url: new URL('https://versionlab.example/search') };

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
  vi.doUnmock('$app/navigation');
  vi.doUnmock('$app/state');
  vi.doUnmock('$lib/api/search');
});

const loadPage = async (search = '?q=api') => {
  pageState.url = new URL(`https://versionlab.example/search${search}`);
  vi.doMock('$app/navigation', () => ({ goto }));
  vi.doMock('$app/state', () => ({
    page: pageState,
  }));
  vi.doMock('$lib/api/search', () => ({
    fetchRepositorySearch: fetchSearchMock,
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
