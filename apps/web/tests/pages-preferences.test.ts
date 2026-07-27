import { fireEvent, render, waitFor } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';

const goto = vi.fn(() => Promise.resolve());
const initialiseAuth = vi.fn();
const listLoreTokens = vi.fn();
const createLoreToken = vi.fn();
const revokeLoreToken = vi.fn();
const authState = {
  status: 'authenticated',
  isAuthenticated: true,
};

const token = {
  id: '11111111-1111-4111-8111-111111111111',
  name: 'Workstation',
  scopes: 'lore:read',
  expires_at: '2027-01-01T00:00:00Z',
  created_at: '2026-01-01T00:00:00Z',
};

const loadPage = async () => {
  vi.doMock('$app/navigation', () => ({ goto }));
  vi.doMock('$app/paths', () => ({ resolve: (path: string) => path }));
  vi.doMock('$app/state', () => ({}));
  vi.doMock('$lib/api/auth', () => ({
    createLoreToken,
    listLoreTokens,
    revokeLoreToken,
  }));
  vi.doMock('$lib/auth.svelte', () => ({ authState, initialiseAuth }));

  const { default: PreferencesPage } = await import(
    '../src/routes/@me/preferences/+page.svelte'
  );
  return render(PreferencesPage);
};

afterEach(() => {
  vi.clearAllMocks();
  vi.unstubAllGlobals();
  vi.doUnmock('$app/navigation');
  vi.doUnmock('$app/paths');
  vi.doUnmock('$app/state');
  vi.doUnmock('$lib/api/auth');
  vi.doUnmock('$lib/auth.svelte');
});

describe('preferences page', () => {
  it('renders the preferences page and authenticated token form', async () => {
    listLoreTokens.mockResolvedValue([]);
    const view = await loadPage();

    expect(view.getByRole('heading', { name: 'Preferences' })).toBeTruthy();
    expect(
      view.getByRole('heading', { name: 'Authentication token' }),
    ).toBeTruthy();
    expect(view.getByLabelText('Token name')).toBeTruthy();
    expect(view.getByRole('button', { name: 'Regenerate token' })).toBeTruthy();
  });

  it('creates a token and displays the returned token and refreshed list', async () => {
    const createdToken = {
      ...token,
      token: 'sl_token_created',
    };
    listLoreTokens.mockResolvedValueOnce([]).mockResolvedValueOnce([token]);
    createLoreToken.mockResolvedValue(createdToken);
    const view = await loadPage();

    await fireEvent.input(view.getByLabelText('Token name'), {
      target: { value: 'Workstation' },
    });
    const form = view
      .getByRole('button', { name: 'Regenerate token' })
      .closest('form');
    if (!(form instanceof HTMLFormElement))
      throw new Error('Token form was not rendered');
    await fireEvent.submit(form);

    await waitFor(() =>
      expect(createLoreToken).toHaveBeenCalledWith(
        'Workstation',
        'lore:read',
        90,
      ),
    );
    expect(await view.findByDisplayValue('sl_token_created')).toBeTruthy();
    expect(await view.findByText('Workstation')).toBeTruthy();
  });

  it('lists the tokens returned by the API', async () => {
    listLoreTokens.mockResolvedValue([token]);
    const view = await loadPage();

    expect(await view.findByText('Workstation')).toBeTruthy();
    expect(
      view.getByText('lore:read · Expires 2027-01-01T00:00:00Z'),
    ).toBeTruthy();
  });

  it('revokes a token and removes it from the list', async () => {
    listLoreTokens.mockResolvedValue([token]);
    revokeLoreToken.mockResolvedValue(undefined);
    const view = await loadPage();

    await view.findByText('Workstation');
    await fireEvent.click(view.getByRole('button', { name: 'Revoke' }));

    await waitFor(() => expect(revokeLoreToken).toHaveBeenCalledWith(token.id));
    await waitFor(() => expect(view.queryByText('Workstation')).toBeNull());
  });

  it('displays an API error when token loading fails', async () => {
    listLoreTokens.mockRejectedValue(new Error('Token service unavailable'));
    const view = await loadPage();

    expect((await view.findByRole('alert')).textContent).toContain(
      'Token service unavailable',
    );
  });
});
