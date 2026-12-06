import { fireEvent, render, waitFor } from '@testing-library/svelte';
import { readFileSync } from 'node:fs';
import { afterEach, describe, expect, it, vi } from 'vitest';
import AppFooter from '../src/lib/components/AppFooter.svelte';
import AppHeader from '../src/lib/components/AppHeader.svelte';
import RuntimeStatus from '../src/lib/components/RuntimeStatus.svelte';

const healthyPayloads = (): void => {
  vi.stubGlobal(
    'fetch',
    vi.fn((input: RequestInfo | URL) => {
      const path = String(input);
      const payload = path.endsWith('/health')
        ? { status: 'healthy', version: '0.1.0' }
        : { status: 'healthy', version: '0.1.0', components: [{ name: 'database', status: 'ready' }] };
      return Promise.resolve(new Response(JSON.stringify(payload), { status: 200 }));
    }),
  );
};

const layoutSource = readFileSync('src/routes/+layout.svelte', 'utf8');

afterEach(() => {
  vi.unstubAllGlobals();
});

describe('AppHeader', () => {
  it('exposes resolved navigation, active route semantics, and sign-in/register links when anonymous', async () => {
    // Mock fetch to return 401 for /me probe (anonymous)
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response(JSON.stringify({ error: 'unauthorized' }), { status: 401 }))),
    );

    const { container, getByRole } = render(AppHeader);

    expect(getByRole('link', { name: 'Home' }).getAttribute('href')).toBe('/');
    expect(getByRole('link', { name: 'Explore' }).getAttribute('href')).toBe('/explore');
    expect(() => getByRole('link', { name: 'Search' })).toThrow();
    expect(getByRole('search')).toBeTruthy();
    expect(
      getByRole('searchbox', { name: 'Search repositories' }),
    ).toBeTruthy();

    // Auth probe completes, header shows anonymous state
    // There are two Sign in links: one in the mobile menu, one in desktop actions
    await waitFor(() => {
      const signInLinks = container.querySelectorAll('a[href="/sign-in"]');
      expect(signInLinks.length).toBeGreaterThanOrEqual(2);
      const registerLinks = container.querySelectorAll('a[href="/register"]');
      expect(registerLinks.length).toBeGreaterThanOrEqual(2);
    });

    expect(container.querySelector('[aria-current="page"]')).toBeTruthy();

    const menuButton = getByRole('button', { name: /menu/i });
    await fireEvent.click(menuButton);
    expect(menuButton.getAttribute('aria-expanded')).toBe('true');
    await fireEvent.keyDown(document, { key: 'Escape' });
    await waitFor(() => expect(menuButton.getAttribute('aria-expanded')).toBe('false'));
    expect(document.activeElement).toBe(menuButton);
  });
});

describe('public shell', () => {
  it('does not render or import the operational runtime panel', () => {
    expect(layoutSource).not.toContain('RuntimeStatus');
    expect(layoutSource).not.toContain('runtime-region');
    expect(layoutSource).not.toContain('/health');
    expect(layoutSource).not.toContain('/ready');
  });
});

describe('RuntimeStatus', () => {
  it('renders loading then healthy operational status', async () => {
    healthyPayloads();
    const { getByRole, getByText } = render(RuntimeStatus);

    expect(getByRole('status').textContent).toMatch(/checking runtime/i);
    await waitFor(() => expect(getByText(/runtime ready/i)).toBeTruthy());
    expect(getByRole('status').textContent).toMatch(/operational/i);
  });

  it('renders degraded readiness and retries transport failures', async () => {
    const fetchMock = vi.fn().mockRejectedValueOnce(new Error('offline')).mockImplementation((input: RequestInfo | URL) => {
      const payload = String(input).endsWith('/health')
        ? { status: 'healthy', version: '0.1.0' }
        : { status: 'healthy', version: '0.1.0', components: [{ name: 'database', status: 'ready' }] };
      return Promise.resolve(new Response(JSON.stringify(payload), { status: 200 }));
    });
    vi.stubGlobal('fetch', fetchMock);
    const { getByRole, getByText } = render(RuntimeStatus);

    await waitFor(() => expect(getByText(/runtime unavailable/i)).toBeTruthy());
    expect(getByRole('button', { name: /retry/i }).hasAttribute('disabled')).toBe(false);
    await fireEvent.click(getByRole('button', { name: /retry/i }));
    await waitFor(() => expect(fetchMock).toHaveBeenCalledTimes(4));
  });

  it('labels a valid degraded readiness response without relying on color', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((input: RequestInfo | URL) => {
        const payload = String(input).endsWith('/health')
          ? { status: 'healthy', version: '0.1.0' }
          : { status: 'degraded', version: '0.1.0', components: [{ name: 'database', status: 'not_ready' }] };
        return Promise.resolve(new Response(JSON.stringify(payload), { status: 200 }));
      }),
    );
    const { getByRole } = render(RuntimeStatus);

    await waitFor(() => expect(getByRole('status').textContent).toMatch(/runtime degraded/i));
    expect(getByRole('status').textContent).toMatch(/dependencies need attention/i);
  });

  it('renders malformed API payloads as unavailable and keeps retry available', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response(JSON.stringify({ status: 'unknown' }), { status: 200 }))),
    );
    const { getByRole, getByText } = render(RuntimeStatus);

    await waitFor(() => expect(getByText(/runtime unavailable/i)).toBeTruthy());
    expect(getByRole('button', { name: /retry/i }).hasAttribute('disabled')).toBe(false);
  });
});

describe('AppFooter', () => {
  it('renders the shared footer landmark', () => {
    const { getByRole } = render(AppFooter);
    expect(getByRole('contentinfo')).toBeTruthy();
  });
});
