import { render } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';

afterEach(() => {
  vi.unstubAllGlobals();
  vi.doUnmock('$app/navigation');
  vi.doUnmock('$app/paths');
  vi.doUnmock('$app/state');
  vi.doUnmock('$lib/auth.svelte');
});

describe('explore page', () => {
  it('renders the repository discovery placeholder', async () => {
    vi.doMock('$app/navigation', () => ({ goto: vi.fn() }));
    vi.doMock('$app/paths', () => ({ resolve: (path: string) => path }));
    vi.doMock('$app/state', () => ({}));
    vi.doMock('$lib/auth.svelte', () => ({
      authState: { status: 'anonymous', isAuthenticated: false },
      initialiseAuth: vi.fn(),
    }));

    const { default: ExplorePage } = await import(
      '../src/routes/explore/+page.svelte'
    );
    const view = render(ExplorePage);

    expect(view.getByRole('heading', { name: 'Explore' })).toBeTruthy();
    expect(
      view.getByText(
        'This destination is reserved for the repository discovery surface.',
      ),
    ).toBeTruthy();
  });
});
