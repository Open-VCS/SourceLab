import { cleanup, fireEvent, render, waitFor } from '@testing-library/svelte';
import type { RenderResult } from '@testing-library/svelte';
import { afterAll, beforeAll, beforeEach, afterEach, describe, expect, it, vi } from 'vitest';

type UserMenuAuthState = {
  status: 'authenticated';
  isAuthenticated: boolean;
  isAdmin: boolean;
  user: { username: string; email: string };
};

const authStateFor = (isAdmin: boolean): UserMenuAuthState => ({
  status: 'authenticated',
  isAuthenticated: true,
  isAdmin,
  user: { username: 'alice', email: 'alice@example.com' },
});

let UserMenu: typeof import('../src/lib/components/UserMenu.svelte').default;
let authState: UserMenuAuthState;
const signOut = vi.fn().mockResolvedValue(undefined);

beforeAll(async () => {
  vi.doMock('$app/paths', () => ({ resolve: (path: string) => path }));
  vi.doMock('$lib/auth.svelte', () => ({
    get authState() {
      return authState;
    },
    signOut,
  }));
  ({ default: UserMenu } = await import(
    '../src/lib/components/UserMenu.svelte'
  ));
});

beforeEach(() => {
  authState = authStateFor(false);
  signOut.mockClear();
});

const renderUserMenu = (isAdmin: boolean) => {
  authState = authStateFor(isAdmin);
  const view = render(UserMenu);
  return { view, signOut };
};

const openMenu = async (
  view: RenderResult<typeof UserMenu>,
): Promise<void> => {
  await fireEvent.click(
    view.getByRole('button', { name: /account menu for alice/i }),
  );
  await waitFor(() => expect(view.getByRole('menu')).toBeTruthy());
};

afterEach(() => {
  cleanup();
});

afterAll(() => {
  vi.doUnmock('$app/paths');
  vi.doUnmock('$lib/auth.svelte');
});

describe('UserMenu', () => {
  it('opens from the username button and closes with Escape', async () => {
    const { view } = await renderUserMenu(false);
    const trigger = view.getByRole('button', {
      name: /account menu for alice/i,
    });

    expect(trigger.getAttribute('aria-haspopup')).toBe('menu');
    expect(trigger.getAttribute('aria-expanded')).toBe('false');

    await openMenu(view);

    expect(trigger.getAttribute('aria-expanded')).toBe('true');
    expect(view.getByRole('menuitem', { name: 'Profile' })).toBeTruthy();
    expect(view.getByRole('menuitem', { name: 'Settings' })).toBeTruthy();

    await fireEvent.keyDown(window, { key: 'Escape' });

    expect(view.queryByRole('menu')).toBeNull();
    expect(trigger.getAttribute('aria-expanded')).toBe('false');
    await waitFor(() => expect(document.activeElement).toBe(trigger));
  });

  it('closes when the user clicks outside the menu', async () => {
    const { view } = await renderUserMenu(false);
    await openMenu(view);

    await fireEvent.click(document.body);

    expect(view.queryByRole('menu')).toBeNull();
  });

  it('opens with ArrowDown and moves focus to the first item', async () => {
    const { view } = await renderUserMenu(false);
    const trigger = view.getByRole('button', {
      name: /account menu for alice/i,
    });
    trigger.focus();

    await fireEvent.keyDown(trigger, { key: 'ArrowDown' });

    const profile = await waitFor(() =>
      view.getByRole('menuitem', { name: 'Profile' }),
    );
    await waitFor(() => expect(document.activeElement).toBe(profile));
  });

  it('cycles focus with ArrowDown and ArrowUp', async () => {
    const { view } = await renderUserMenu(false);
    await openMenu(view);
    const profile = view.getByRole('menuitem', { name: 'Profile' });
    const settings = view.getByRole('menuitem', { name: 'Settings' });

    await waitFor(() => expect(document.activeElement).toBe(profile));
    await fireEvent.keyDown(view.getByRole('menu'), { key: 'ArrowDown' });
    expect(document.activeElement).toBe(settings);

    await fireEvent.keyDown(view.getByRole('menu'), { key: 'ArrowUp' });
    expect(document.activeElement).toBe(profile);
  });

  it('shows Administration and Server settings only for instance administrators', async () => {
    const admin = await renderUserMenu(true);
    await openMenu(admin.view);
    const serverSettings = admin.view.getByRole('menuitem', {
      name: 'Server settings',
    });
    expect(serverSettings.getAttribute('href')).toBe('/admin/settings');
    expect(admin.view.getByRole('menuitem', { name: 'Administration' }).getAttribute('href')).toBe('/admin');
    cleanup();

    const member = await renderUserMenu(false);
    await openMenu(member.view);
    expect(
      member.view.queryByRole('menuitem', { name: 'Server settings' }),
    ).toBeNull();
    expect(member.view.queryByRole('menuitem', { name: 'Administration' })).toBeNull();
  });

  it('links Profile and Settings to the existing account routes', async () => {
    const { view } = await renderUserMenu(false);
    await openMenu(view);

    expect(
      view.getByRole('menuitem', { name: 'Profile' }).getAttribute('href'),
    ).toBe('/@me');
    expect(
      view.getByRole('menuitem', { name: 'Settings' }).getAttribute('href'),
    ).toBe('/@me/preferences');
  });

  it('logs out through the shared sign-out action and closes the menu', async () => {
    const { view, signOut } = await renderUserMenu(false);
    await openMenu(view);

    await fireEvent.click(view.getByRole('menuitem', { name: 'Log out' }));

    await waitFor(() => expect(signOut).toHaveBeenCalledOnce());
    expect(view.queryByRole('menu')).toBeNull();
  });
});
