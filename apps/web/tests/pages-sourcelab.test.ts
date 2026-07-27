import { render } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';

afterEach(() => {
  vi.unstubAllGlobals();
  vi.doUnmock('$app/navigation');
  vi.doUnmock('$app/paths');
  vi.doUnmock('$app/state');
  vi.doUnmock('$lib/auth.svelte');
});

describe('sourcelab repository page', () => {
  it('renders the repository browsing placeholder', async () => {
    vi.doMock('$app/navigation', () => ({ goto: vi.fn() }));
    vi.doMock('$app/paths', () => ({ resolve: (path: string) => path }));
    vi.doMock('$app/state', () => ({}));
    vi.doMock('$lib/auth.svelte', () => ({
      authState: { status: 'anonymous', isAuthenticated: false },
      initialiseAuth: vi.fn(),
    }));

    const { default: SourcelabPage } = await import(
      '../src/routes/sourcelab/sourcelab/+page.svelte'
    );
    const view = render(SourcelabPage);

    expect(
      view.getByRole('heading', { name: 'sourcelab/sourcelab' }),
    ).toBeTruthy();
    expect(
      view.getByText(
        'This destination is reserved for the repository browsing surface.',
      ),
    ).toBeTruthy();
  });
});
