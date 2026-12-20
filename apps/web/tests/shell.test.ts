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
  it('checks on demand and labels only what the service reported', async () => {
    healthyPayloads();
    const { getByRole, getByText } = render(RuntimeStatus);
    expect(getByRole('status').textContent).toMatch(/not checked yet/i);
    expect(fetch).not.toHaveBeenCalled();
    await fireEvent.click(getByRole('button', { name: 'Check readiness' }));
    await waitFor(() => expect(getByText('Ready at last check')).toBeTruthy());
    expect(getByText('Not reported')).toBeTruthy();
    expect(getByRole('status').textContent).not.toMatch(/all systems operational/i);
    expect(fetch).toHaveBeenCalledTimes(1);
  });

  it('can retry a transport failure without a page reload', async () => {
    const fetchMock = vi.fn().mockRejectedValueOnce(new Error('offline'))
      .mockResolvedValueOnce(Response.json({ status: 'healthy', version: '0.1.0', components: [{ name: 'database', status: 'ready' }] }));
    vi.stubGlobal('fetch', fetchMock);
    const { getByRole, getByText } = render(RuntimeStatus);
    await fireEvent.click(getByRole('button', { name: 'Check readiness' }));
    await waitFor(() => expect(getByRole('status').textContent).toMatch(/could not verify readiness/i));
    await fireEvent.click(getByRole('button', { name: 'Check again' }));
    await waitFor(() => expect(getByText('Ready at last check')).toBeTruthy());
    expect(fetchMock).toHaveBeenCalledTimes(2);
  });

  it('labels a valid degraded readiness response without relying on color', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => Response.json({ status: 'degraded', version: 'test', components: [
      { name: 'database', status: 'ready' }, { name: 'lore', status: 'not_ready', message: 'private diagnostic' },
    ] }, { status: 503 })));
    const { getByRole, getByText } = render(RuntimeStatus);
    await fireEvent.click(getByRole('button', { name: 'Check readiness' }));
    await waitFor(() => expect(getByText('Not ready at last check')).toBeTruthy());
    expect(getByText('Ready')).toBeTruthy();
    expect(getByText('Not ready')).toBeTruthy();
    expect(getByRole('status').textContent).not.toContain('private diagnostic');
  });

  it('renders malformed API payloads as unverifiable and keeps retry available', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => Response.json({ status: 'unknown' })));
    const { getByRole } = render(RuntimeStatus);
    await fireEvent.click(getByRole('button', { name: 'Check readiness' }));
    await waitFor(() => expect(getByRole('status').textContent).toMatch(/could not verify readiness/i));
    expect(getByRole('button', { name: 'Check again' }).hasAttribute('aria-disabled')).toBe(false);
  });
});

describe('AppFooter', () => {
  it('renders the shared footer landmark', () => {
    const { getByRole } = render(AppFooter);
    expect(getByRole('contentinfo')).toBeTruthy();
  });
});
