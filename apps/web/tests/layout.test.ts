import { render } from '@testing-library/svelte';
import { createRawSnippet } from 'svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';

afterEach(() => {
  vi.unstubAllGlobals();
  vi.doUnmock('$app/navigation');
  vi.doUnmock('$app/paths');
  vi.doUnmock('$app/state');
  vi.doUnmock('$lib/auth.svelte');
});

describe('application layout', () => {
  it('renders the shared header, skip link, main content, and footer', async () => {
    vi.doMock('$app/navigation', () => ({ goto: vi.fn(), afterNavigate: vi.fn() }));
    vi.doMock('$app/paths', () => ({ resolve: (path: string) => path }));
    vi.doMock('$app/state', () => ({ page: { route: { id: '/' }, url: { pathname: '/' } } }));
    vi.doMock('$lib/auth.svelte', () => ({
      authState: { status: 'anonymous', isAuthenticated: false },
      initialiseAuth: vi.fn(),
      signOut: vi.fn(),
    }));

    const { default: Layout } = await import('../src/routes/+layout.svelte');
    const children = createRawSnippet(() => ({ render: () => '<span></span>' }));
    const view = render(Layout, { props: { children } });

    expect(
      view.getByRole('link', { name: 'Skip to main content' }),
    ).toBeTruthy();
    expect(view.getByRole('banner')).toBeTruthy();
    expect(view.getByRole('contentinfo').textContent).toContain(
      'Native + self-managed by design',
    );
    expect(view.getByRole('main')).toBeTruthy();
    expect(view.getByRole('link', { name: 'VersionLab home' })).toBeTruthy();
    expect(view.getByRole('search')).toBeTruthy();
    expect(
      view.getByRole('searchbox', { name: 'Search repositories' }),
    ).toBeTruthy();
  });
});
