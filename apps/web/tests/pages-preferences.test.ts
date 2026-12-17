import { cleanup, fireEvent, render, waitFor, within } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { IssueEmailPreference } from '../src/lib/api/notification-preferences';

const goto = vi.fn(() => Promise.resolve());
const initialiseAuth = vi.fn();
const listLoreTokens = vi.fn();
const createLoreToken = vi.fn();
const revokeLoreToken = vi.fn();
const readIssueEmailPreference = vi.fn<(signal: AbortSignal) => Promise<IssueEmailPreference>>();
const saveIssueEmailPreference = vi.fn<(enabled: boolean, signal: AbortSignal) => Promise<IssueEmailPreference>>();
const emailDisabledByOperator = 'Email notifications are disabled by the deployment operator.';
const emailDefault: IssueEmailPreference = {
  issue_opened: false,
  verified: false,
  can_enable: false,
  can_disable: true,
  reason: emailDisabledByOperator,
};
const emailEligible: IssueEmailPreference = {
  issue_opened: false,
  verified: true,
  can_enable: true,
  can_disable: true,
};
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
    fetchAccountCredentialStatus: async () => ({
      has_local_password: true,
      requires_factor: false,
    }),
    listLoreTokens,
    revokeLoreToken,
    loadTOTP: async () => ({ enabled: false, enrollment_available: false }),
  }));
  vi.doMock('$lib/auth.svelte', () => ({ authState, initialiseAuth }));
  vi.doMock('$lib/api/notification-preferences', () => ({
    readNotificationPreferences: async () => ({ issues: true, pull_requests: true, reviews: true }),
    readIssueEmailPreference,
    saveIssueEmailPreference,
  }));

  const { default: PreferencesPage } = await import(
    '../src/routes/@me/preferences/+page.svelte'
  );
  return render(PreferencesPage);
};

async function findIssueEmailControl(view: Awaited<ReturnType<typeof loadPage>>) {
  const email = within(view.getByRole('region', { name: 'Email notifications', exact: true }));
  const option = await email.findByRole('checkbox', { name: 'New issues on watched repositories' });
  return { email, option };
}

beforeEach(() => {
  readIssueEmailPreference.mockReset().mockResolvedValue(emailDefault);
  saveIssueEmailPreference.mockReset();
});

afterEach(() => {
  cleanup();
  vi.useRealTimers();
  vi.clearAllMocks();
  vi.unstubAllGlobals();
  vi.doUnmock('$app/navigation');
  vi.doUnmock('$app/paths');
  vi.doUnmock('$app/state');
  vi.doUnmock('$lib/api/auth');
  vi.doUnmock('$lib/auth.svelte');
  vi.doUnmock('$lib/api/notification-preferences');
});

describe('preferences page', () => {
  it('renders the preferences page and authenticated token form', async () => {
    listLoreTokens.mockResolvedValue([]);
    const view = await loadPage();

    expect(view.getByRole('heading', { name: 'Preferences' })).toBeTruthy();
    const issues = await view.findByRole('checkbox', { name: 'Issues' });
    expect(issues).toHaveProperty('checked', true);
    const { email, option } = await findIssueEmailControl(view);
    expect(option).toHaveProperty('checked', false);
    expect(option).toHaveProperty('disabled', true);
    expect(email.getByText(emailDisabledByOperator)).toBeTruthy();
    expect(
      view.getByRole('heading', { name: 'Authentication token' }),
    ).toBeTruthy();
    expect(view.getByLabelText('Token name')).toBeTruthy();
    expect(
      await view.findByRole('button', { name: 'Change login email' }),
    ).toBeTruthy();
    expect(view.getByRole('button', { name: 'Change password' })).toBeTruthy();
    expect(view.getByRole('button', { name: 'Regenerate token' })).toBeTruthy();
  });

  it('asks an unverified account to verify before enabling watched issue email', async () => {
    listLoreTokens.mockResolvedValue([]);
    readIssueEmailPreference.mockResolvedValue({
      ...emailDefault,
      reason: 'Verify your current email in Preferences before enabling email.',
    });
    const view = await loadPage();
    const { email, option } = await findIssueEmailControl(view);

    expect(option).toHaveProperty('checked', false);
    expect(option).toHaveProperty('disabled', true);
    expect(email.getByText(/Verify your current email in Preferences/)).toBeTruthy();
    expect(email.getByRole('link', { name: 'Verify your email' }).getAttribute('href'))
      .toBe('/@me/preferences#email-verification');
    expect(saveIssueEmailPreference).not.toHaveBeenCalled();
  });

  it('lets a verified account opt in and out without changing in-app issues', async () => {
    listLoreTokens.mockResolvedValue([]);
    readIssueEmailPreference.mockResolvedValue(emailEligible);
    saveIssueEmailPreference
      .mockResolvedValueOnce({ ...emailEligible, issue_opened: true })
      .mockResolvedValueOnce(emailEligible);
    const view = await loadPage();
    const { email, option } = await findIssueEmailControl(view);
    const inApp = await view.findByRole('checkbox', { name: 'Issues', exact: true });

    expect(option).toHaveProperty('disabled', false);
    expect(option).toHaveProperty('checked', false);
    await fireEvent.click(option);
    expect((await email.findByRole('status')).textContent).toBe('New issue emails are on.');
    expect(option).toHaveProperty('checked', true);
    expect(saveIssueEmailPreference).toHaveBeenNthCalledWith(1, true, expect.any(AbortSignal));
    expect(inApp).toHaveProperty('checked', true);

    await fireEvent.click(option);
    expect((await email.findByRole('status')).textContent).toBe('New issue emails are off.');
    expect(option).toHaveProperty('checked', false);
    expect(saveIssueEmailPreference).toHaveBeenNthCalledWith(2, false, expect.any(AbortSignal));
    expect(inApp).toHaveProperty('checked', true);
  });

  it('restores the saved email preference and allows retry after a failed save', async () => {
    listLoreTokens.mockResolvedValue([]);
    readIssueEmailPreference.mockResolvedValue(emailEligible);
    saveIssueEmailPreference
      .mockRejectedValueOnce(new Error('Email preference temporarily unavailable.'))
      .mockResolvedValueOnce({ ...emailEligible, issue_opened: true });
    const view = await loadPage();
    const { email, option } = await findIssueEmailControl(view);

    await fireEvent.click(option);
    expect((await email.findByRole('alert')).textContent).toBe('Email preference temporarily unavailable.');
    expect(option).toHaveProperty('checked', false);
    expect(option).toHaveProperty('disabled', false);
    expect(email.queryByRole('status')).toBeNull();

    await fireEvent.click(option);
    expect((await email.findByRole('status')).textContent).toBe('New issue emails are on.');
    expect(option).toHaveProperty('checked', true);
    expect(email.queryByRole('alert')).toBeNull();
  });

  it('loads tokens only once when the authenticated page rerenders', async () => {
    // Given an authenticated page whose initial token request is pending.
    let resolveTokens: (value: (typeof token)[]) => void = () => undefined;
    listLoreTokens.mockImplementationOnce(
      () =>
        new Promise((resolve) => {
          resolveTokens = resolve;
        }),
    );
    const view = await loadPage();

    // When the page rerenders before the first request completes.
    await view.rerender({});
    resolveTokens([]);

    // Then the loaded guard prevents a duplicate request.
    await waitFor(() => expect(listLoreTokens).toHaveBeenCalledOnce());
    expect(view.getByText('No managed tokens yet.')).toBeTruthy();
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

  it('shows loading state, supports write scope, and copies a created token', async () => {
    let resolveTokens: (value: (typeof token)[]) => void = () => undefined;
    listLoreTokens.mockImplementationOnce(
      () =>
        new Promise((resolve) => {
          resolveTokens = resolve;
        }),
    );
    const view = await loadPage();
    expect(view.getByText('Loading tokens…')).toBeTruthy();
    resolveTokens([]);
    await waitFor(() =>
      expect(view.getByText('No managed tokens yet.')).toBeTruthy(),
    );

    listLoreTokens.mockResolvedValueOnce([]).mockResolvedValueOnce([token]);
    createLoreToken.mockResolvedValue({ ...token, token: 'secret-token' });
    await fireEvent.input(view.getByLabelText('Token name'), {
      target: { value: '  ' },
    });
    await fireEvent.change(view.getByLabelText('Scope'), {
      target: { value: 'lore:write' },
    });
    await fireEvent.submit(
      view
        .getByRole('button', { name: 'Regenerate token' })
        .closest('form') as HTMLFormElement,
    );
    await waitFor(() =>
      expect(createLoreToken).toHaveBeenCalledWith(
        'Lore CLI token',
        'lore:read lore:write',
        90,
      ),
    );

    const writeText = vi.fn<() => Promise<void>>().mockResolvedValue(undefined);
    vi.stubGlobal('navigator', { clipboard: { writeText } });
    vi.useFakeTimers();
    await fireEvent.click(
      await view.findByRole('button', { name: 'Copy token' }),
    );
    await vi.runAllTicks();
    expect(writeText).toHaveBeenCalledWith('secret-token');
    expect(view.getByRole('button', { name: 'Copied' })).toBeTruthy();
    await vi.advanceTimersByTimeAsync(2400);
    expect(view.getByRole('button', { name: 'Copy token' })).toBeTruthy();
  });

  it('copies the lore CLI login command with remote URL', async () => {
    const createdToken = {
      ...token,
      token: 'sl_secret_value',
      remote_url: 'lore://myhost:41337',
      auth_url: 'https://auth.example.com',
    };
    listLoreTokens.mockResolvedValueOnce([]).mockResolvedValueOnce([token]);
    createLoreToken.mockResolvedValue(createdToken);
    const view = await loadPage();

    const regenerateForm = view.getByRole('button', { name: 'Regenerate token' }).closest('form');
    if (!regenerateForm) throw new Error('Regenerate token control is not inside a form');
    await fireEvent.submit(regenerateForm);
    await view.findByDisplayValue('sl_secret_value');

    const writeText = vi.fn().mockResolvedValue(undefined);
    vi.stubGlobal('navigator', { clipboard: { writeText } });

    await fireEvent.click(
      await view.findByRole('button', { name: 'Copy command' }),
    );
    expect(writeText).toHaveBeenCalledWith(
      "LORE_TOKEN='sl_secret_value' lore auth login lore://myhost:41337 --token-type lore --auth-url 'https://auth.example.com'",
    );
  });

  it('shows create, login, and clone instructions with the advertised auth URL', async () => {
    const createdToken = {
      ...token,
      token: 'sl_secret_value',
      remote_url: 'lore://myhost:41337',
      auth_url: 'https://auth.example.com',
    };
    listLoreTokens.mockResolvedValueOnce([]).mockResolvedValueOnce([token]);
    createLoreToken.mockResolvedValue(createdToken);
    const view = await loadPage();

    const regenerateForm = view.getByRole('button', { name: 'Regenerate token' }).closest('form');
    if (!regenerateForm) throw new Error('Regenerate token control is not inside a form');
    await fireEvent.submit(regenerateForm);
    await view.findByDisplayValue('sl_secret_value');

    expect(view.getByText('Use it with the Lore CLI')).toBeTruthy();
    expect(
      view.getByText(
        "LORE_TOKEN='sl_secret_value' lore auth login lore://myhost:41337 --token-type lore --auth-url 'https://auth.example.com'",
      ),
    ).toBeTruthy();
    expect(view.getByText('lore clone lore://myhost:41337')).toBeTruthy();
    expect(view.queryByText(/No auth URL was advertised/)).toBeNull();
  });

  it('falls back to the page origin and says so when auth_url is absent', async () => {
    const createdToken = {
      ...token,
      token: 'sl_secret_value',
      remote_url: 'lore://myhost:41337',
    };
    listLoreTokens.mockResolvedValueOnce([]).mockResolvedValueOnce([token]);
    createLoreToken.mockResolvedValue(createdToken);
    const view = await loadPage();

    const regenerateForm = view.getByRole('button', { name: 'Regenerate token' }).closest('form');
    if (!regenerateForm) throw new Error('Regenerate token control is not inside a form');
    await fireEvent.submit(regenerateForm);
    await view.findByDisplayValue('sl_secret_value');

    expect(
      view.getByText(/No auth URL was advertised; using this page's origin/),
    ).toBeTruthy();
  });

  it('shows create, revoke, and clipboard errors', async () => {
    listLoreTokens.mockResolvedValue([token]);
    createLoreToken.mockRejectedValue(new Error('create failed'));
    revokeLoreToken.mockRejectedValue(new Error('revoke failed'));
    const view = await loadPage();
    const form = view
      .getByRole('button', { name: 'Regenerate token' })
      .closest('form');
    if (!(form instanceof HTMLFormElement))
      throw new Error('Token form was not rendered');
    await fireEvent.submit(form);
    expect((await view.findByRole('alert')).textContent).toContain(
      'create failed',
    );
    await fireEvent.click(view.getByRole('button', { name: 'Revoke' }));
    await waitFor(() =>
      expect(view.getByRole('alert').textContent).toContain('revoke failed'),
    );

    createLoreToken.mockResolvedValue({ ...token, token: 'secret-token' });
    listLoreTokens.mockResolvedValue([token]);
    await fireEvent.submit(form);
    await view.findByRole('button', { name: 'Copy token' });
    vi.stubGlobal('navigator', {
      clipboard: { writeText: vi.fn().mockRejectedValue(new Error('denied')) },
    });
    await fireEvent.click(view.getByRole('button', { name: 'Copy token' }));
    await waitFor(() =>
      expect(view.getByRole('alert').textContent).toContain('Unable to copy'),
    );
  });
});
