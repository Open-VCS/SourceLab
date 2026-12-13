import { readFileSync } from 'node:fs';
import { render, waitFor } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';

const source = readFileSync('src/routes/ProductShowcase.svelte', 'utf8');
type LandingAuthState = {
  status: string;
  isAuthenticated: boolean;
  isLoading: boolean;
  user: { username: string } | null;
  error: null;
};
const goto = vi.fn();
const landingAuthState: LandingAuthState = {
  status: 'anonymous',
  isAuthenticated: false,
  isLoading: false,
  user: null,
  error: null,
};

afterEach(() => {
  goto.mockClear();
  vi.doUnmock('$app/navigation');
  vi.doUnmock('$lib/auth.svelte');
});

describe('landing page contract', () => {
  it('renders the landing content for anonymous visitors', async () => {
    vi.doMock('$app/navigation', () => ({ goto }));
    vi.doMock('$lib/auth.svelte', () => ({
      authState: landingAuthState,
      initialiseAuth: vi.fn(),
    }));

    const { default: LandingPage } = await import('../src/routes/ProductShowcase.svelte');
    const { container, getByText } = render(LandingPage);

    expect(container.querySelector('.landing')).toBeTruthy();
    expect(getByText('SourceLab')).toBeTruthy();
    expect(
      container.querySelector('a[href="/explore"]')?.textContent,
    ).toContain('Explore repositories');
    expect(getByText('Create your account')).toBeTruthy();
  });

  it('redirects authenticated visitors to the dashboard', async () => {
    vi.doMock("$app/navigation", () => ({ goto }));
    vi.doMock("$lib/auth.svelte", () => ({ authState: landingAuthState, initialiseAuth: vi.fn() }));
    landingAuthState.status = 'authenticated';
    landingAuthState.isAuthenticated = true;
    landingAuthState.user = { username: 'alice' };

    const { default: LandingPage } = await import('../src/routes/+page.svelte');
    render(LandingPage);

    await waitFor(() =>
      expect(goto).toHaveBeenCalledWith('/dashboard', { replaceState: true }),
    );
  });

  it('keeps one proposition and real navigation CTAs', () => {
    expect((source.match(/<h1\b/g) ?? []).length).toBe(1);
    expect(source).toContain('class="hero__content"');
    expect(source).toContain('href="/explore"');
    expect(source).toContain('href="/sign-in"');
    expect(source).toContain('href="/register"');
  });

  it('tells the truthful SourceLab story with three specific capabilities', () => {
    expect(source).toContain('class="capability-band"');
    expect(source.match(/<article>/g)).toHaveLength(3);
    expect(source).toContain('Review in context');
    expect(source).toContain('Native to Lore');
    expect(source).toContain('Self-hosted by design');
  });

  it('does not present fake product data or operational checks', () => {
    for (const forbidden of [
      'sample',
      'illustrative',
      'preview-001',
      'RuntimeStatus',
      '/health',
      '/ready',
      'landingPreviewFixture',
    ]) {
      expect(source).not.toContain(forbidden);
    }
    expect(source).not.toContain('repository__');
    expect(source).not.toContain('role="tablist"');
  });
});
