import { readFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import { cleanup, fireEvent, render, waitFor } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';
import BrandMark from '../src/lib/components/BrandMark.svelte';
import Icon from '../src/lib/components/Icon.svelte';
import { iconNames } from '../src/lib/components/icon';

const headerAuthState: {
  status: string;
  isAuthenticated: boolean;
  user: { username: string } | undefined;
} = {
  status: 'authenticated',
  isAuthenticated: true,
  user: { username: 'alice' },
};

afterEach(() => {
  cleanup();
  vi.doUnmock('$lib/api/client');
  vi.doUnmock('$lib/auth.svelte');
  vi.doUnmock('$app/navigation');
  vi.doUnmock('$app/paths');
});

describe('BrandMark', () => {
  it('exposes a named brand and hides decorative SVG paths', () => {
    const { container, getByText } = render(BrandMark);
    expect(getByText('SourceLab')).toBeTruthy();
    expect(container.querySelector('svg')?.getAttribute('aria-hidden')).toBe(
      'true',
    );
  });

  it('references only declared design tokens in its scoped styles', () => {
    const readSource = (path: string) =>
      readFileSync(fileURLToPath(new URL(path, import.meta.url)), 'utf8');
    const componentSource = readSource(
      '../src/lib/components/BrandMark.svelte',
    );
    const appCss = readSource('../src/app.css');
    const designContract = readSource('../../../DESIGN.md');
    const declared = new Set(
      [
        ...appCss.matchAll(/(--[\w-]+)\s*:/g),
        ...designContract.matchAll(/`(--[\w-]+)`/g),
      ].map(([, token]) => token),
    );
    const scopedStyles =
      componentSource.match(/<style>[\s\S]*?<\/style>/)?.[0] ?? '';
    const references = [...scopedStyles.matchAll(/var\((--[\w-]+)/g)].map(
      ([, token]) => token,
    );

    expect(references.length).toBeGreaterThan(0);
    expect(references.every((token) => declared.has(token))).toBe(true);
  });

  it('uses the resolved root route instead of a hardcoded href', () => {
    const { container } = render(BrandMark);
    expect(container.querySelector('a')?.getAttribute('href')).toBe('/');
    expect(
      readFileSync('src/lib/components/BrandMark.svelte', 'utf8'),
    ).toContain("import { resolve } from '$app/paths';");
  });
});

describe('Icon', () => {
  it('renders every finite icon name as an accessible decorative SVG', () => {
    for (const name of iconNames) {
      const { container } = render(Icon, { name });
      expect(container.querySelector('svg')?.getAttribute('aria-hidden')).toBe(
        'true',
      );
    }
  });

  it('exposes a labeled icon as an image without aria-hidden', () => {
    const { container } = render(Icon, {
      name: 'search',
      label: 'Search repositories',
    });
    const icon = container.querySelector('svg');
    expect(icon?.getAttribute('role')).toBe('img');
    expect(icon?.getAttribute('aria-label')).toBe('Search repositories');
    expect(icon?.hasAttribute('aria-hidden')).toBe(false);
  });

  it('includes neutral folder and file-text icons', () => {
    expect(iconNames).toEqual(expect.arrayContaining(['file-text', 'folder']));
    for (const name of ['file-text', 'folder'] as const) {
      const { container } = render(Icon, { name });
      expect(container.querySelector('svg path')).toBeTruthy();
      expect(container.querySelector('svg')?.getAttribute('aria-hidden')).toBe(
        'true',
      );
    }
  });
});

describe('authenticated shell components', () => {
  it('signs out from the authenticated header and closes the menu', async () => {
    const signOut = vi.fn().mockResolvedValue(undefined);
    const goto = vi.fn();
    vi.doMock('$app/navigation', () => ({ goto }));
    vi.doMock('$app/paths', () => ({
      resolve: (path: string) => `http://localhost${path}`,
    }));
    vi.doMock('$lib/auth.svelte', () => ({
      authState: headerAuthState,
      initialiseAuth: vi.fn(),
      signOut,
    }));

    const { default: AppHeader } = await import(
      '../src/lib/components/AppHeader.svelte'
    );
    const view = render(AppHeader);
    const menuButton = view.getByRole('button', { name: /open menu/i });

    const createButton = view.getByRole('button', { name: 'Create' });
    await fireEvent.click(createButton);
    expect(view.getByRole('menu')).toBeTruthy();
    await fireEvent.keyDown(window, { key: 'Escape' });
    expect(view.queryByRole('menu')).toBeNull();
    await fireEvent.click(createButton);
    await fireEvent.click(
      view.getByRole('menuitem', { name: /new repository/i }),
    );
    await fireEvent.click(createButton);
    await fireEvent.keyDown(window, { key: 'Escape' });
    expect(view.queryByRole('menu')).toBeNull();

    await fireEvent.click(menuButton);
    expect(menuButton.getAttribute('aria-expanded')).toBe('true');
    const mobileSignOut = view.container.querySelector<HTMLButtonElement>(
      '.nav-auth .sign-out',
    );
    expect(mobileSignOut).not.toBeNull();
    if (mobileSignOut) await fireEvent.click(mobileSignOut);

    await waitFor(() => expect(signOut).toHaveBeenCalledOnce());
    expect(menuButton.getAttribute('aria-expanded')).toBe('false');
    expect(view.getAllByText('alice')).toHaveLength(2);
    expect(goto).toHaveBeenCalledWith('/repositories/new');
  });

  it('shows anonymous navigation in both desktop and mobile header menus', async () => {
    // Given an anonymous auth state.
    headerAuthState.status = 'anonymous';
    headerAuthState.isAuthenticated = false;
    headerAuthState.user = undefined;

    const { default: AppHeader } = await import(
      '../src/lib/components/AppHeader.svelte'
    );
    const view = render(AppHeader);

    // When the anonymous header is rendered and opened.
    expect(view.getAllByRole('link', { name: 'Sign in' })).toHaveLength(2);
    expect(view.getAllByRole('link', { name: 'Register' })).toHaveLength(2);
    await fireEvent.click(view.getByRole('button', { name: /open menu/i }));

    // Then the mobile navigation also exposes the anonymous actions.
    expect(view.container.querySelector('.nav-auth .auth-link')).toBeTruthy();
  });

  it('shows the fallback message when runtime rejects with a non-Error value', async () => {
    vi.doMock('$lib/api/client', () => ({
      fetchHealth: vi
        .fn()
        .mockResolvedValue({ status: 'healthy', version: '0.1.0' }),
      fetchReadiness: vi.fn().mockRejectedValue('offline'),
    }));

    const { default: RuntimeStatus } = await import(
      '../src/lib/components/RuntimeStatus.svelte'
    );
    const view = render(RuntimeStatus);

    await waitFor(() =>
      expect(
        view.getByText('The runtime returned an invalid response.'),
      ).toBeTruthy(),
    );
    expect(
      view.getByRole('button', { name: 'Retry' }).hasAttribute('disabled'),
    ).toBe(false);
  });
});

describe('personal preferences navigation', () => {
  it('links account settings to the personal preferences route', () => {
    const source = readFileSync(
      'src/lib/dashboard/DashboardSidebar.svelte',
      'utf8',
    );
    expect(source).toContain('href="/@me/preferences"');
    expect(source).not.toContain(
      '<button class="icon-button" type="button" aria-label="Account settings">',
    );
  });

  it('defines the authenticated Lore token states and controls', () => {
    const source = readFileSync(
      'src/routes/@me/preferences/+page.svelte',
      'utf8',
    );
    expect(source).toContain('export const prerender = false;');
    expect(source).toContain('<h1 id="preferences-title">Preferences</h1>');
    expect(source).toContain('Copy token');
    expect(source).toContain('Regenerate');
    expect(source).toContain('aria-live="polite"');
  });
});
