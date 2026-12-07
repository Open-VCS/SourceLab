import { cleanup, render, fireEvent, waitFor } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
  vi.doUnmock('$app/navigation');
  vi.doUnmock('$app/paths');
  vi.doUnmock('$app/state');
  vi.doUnmock('$lib/auth.svelte');
});

const authenticate = vi.fn<() => Promise<boolean>>();
const goto = vi.fn(() => Promise.resolve());
const authState: { status: string; isAuthenticated: boolean; error: string | null } = {
  status: 'anonymous',
  isAuthenticated: false,
  error: null,
};

const pageState = { url: new URL('http://localhost/sign-in') };

vi.doMock('$app/navigation', () => ({ goto }));
vi.doMock('$app/paths', () => ({ resolve: (path: string) => path }));
vi.doMock('$app/state', () => ({ page: pageState }));
vi.doMock('$lib/auth.svelte', () => ({
  authState,
  authenticate,
  registerUser: vi.fn(),
  initialiseAuth: vi.fn(),
}));

const signInImport = import('../src/routes/sign-in/+page.svelte');

const loadPage = async (
  error: string | null = null,
  url = 'http://localhost/sign-in',
) => {
  authState.error = error;
  pageState.url = new URL(url);

  const { default: SignInPage } = await signInImport;
  return render(SignInPage);
};

describe('sign-in page', () => {
  it('renders email and password fields', async () => {
    const view = await loadPage();

    expect(view.getByLabelText('Email')).toBeTruthy();
    expect(view.getByLabelText('Password')).toBeTruthy();
    expect(view.getByRole('button', { name: 'Sign in' })).toBeTruthy();
  });

  it('marks the identifier for password managers and disables mobile text mangling', async () => {
    const view = await loadPage();
    const email = view.getByLabelText('Email');
    const password = view.getByLabelText('Password');

    // Password managers pair `username` with `current-password`; the extra
    // attributes stop mobile keyboards from capitalising or autocorrecting the
    // identifier and password.
    expect(email.getAttribute('autocomplete')).toBe('username');
    expect(email.getAttribute('autocapitalize')).toBe('none');
    expect(email.getAttribute('autocorrect')).toBe('off');
    expect(email.getAttribute('spellcheck')).toBe('false');
    expect(email.getAttribute('inputmode')).toBe('email');
    expect(password.getAttribute('autocomplete')).toBe('current-password');
    expect(password.getAttribute('autocapitalize')).toBe('none');
    expect(password.getAttribute('autocorrect')).toBe('off');
    expect(password.getAttribute('spellcheck')).toBe('false');
  });

  it('authenticates and navigates to the dashboard on success', async () => {
    authenticate.mockResolvedValue(true);
    const view = await loadPage();
    const email = view.getByLabelText('Email');
    const password = view.getByLabelText('Password');
    const form = view.getByRole('button', { name: 'Sign in' }).closest('form');

    if (!(form instanceof HTMLFormElement)) throw new Error('Sign-in form was not rendered');

    await fireEvent.input(email, { target: { value: 'alice@example.com' } });
    await fireEvent.input(password, { target: { value: 'correct horse battery staple' } });
    await fireEvent.submit(form);

    await waitFor(() => expect(authenticate).toHaveBeenCalledWith('alice@example.com', 'correct horse battery staple'));
    await waitFor(() => expect(goto).toHaveBeenCalledWith('/', { replaceState: true }));
  });

  it('submits credentials that were filled without input events', async () => {
    // Password managers can set the DOM value directly without dispatching the
    // input events that `bind:value` listens for. The form must still submit the
    // values the user can see.
    authenticate.mockResolvedValue(false);
    const view = await loadPage();
    const email = view.getByLabelText('Email') as HTMLInputElement;
    const password = view.getByLabelText('Password') as HTMLInputElement;
    const form = view.getByRole('button', { name: 'Sign in' }).closest('form');

    if (!(form instanceof HTMLFormElement)) throw new Error('Sign-in form was not rendered');

    email.value = 'alice@example.com';
    password.value = 'correct horse battery staple';
    await fireEvent.submit(form);

    await waitFor(() =>
      expect(authenticate).toHaveBeenCalledWith('alice@example.com', 'correct horse battery staple'),
    );
  });

  it('shows the authentication error after a failed submission', async () => {
    authenticate.mockResolvedValue(false);
    const view = await loadPage('Invalid email or password');
    const form = view.getByRole('button', { name: 'Sign in' }).closest('form');

    if (!(form instanceof HTMLFormElement)) throw new Error('Sign-in form was not rendered');

    await fireEvent.submit(form);

    await waitFor(() => expect(view.getByRole('alert').textContent).toContain('Invalid email or password'));
  });

  it('disables the form and changes the button text while submitting', async () => {
    let resolveSubmission: (value: boolean) => void = () => undefined;
    authenticate.mockImplementation(
      () => new Promise<boolean>((resolve) => {
        resolveSubmission = resolve;
      }),
    );
    const view = await loadPage();
    const form = view.getByRole('button', { name: 'Sign in' }).closest('form');

    if (!(form instanceof HTMLFormElement)) throw new Error('Sign-in form was not rendered');

    await fireEvent.submit(form);

    expect(view.getByRole('button', { name: 'Signing in…' }).hasAttribute('disabled')).toBe(true);
    expect(view.getByLabelText('Email').hasAttribute('disabled')).toBe(true);
    resolveSubmission(false);
  });

  it('returns to the requested same-origin page after sign-in', async () => {
    authenticate.mockResolvedValue(true);
    const view = await loadPage(
      null,
      'http://localhost/sign-in?return_to=%2Fdevice%3Fuser_code%3DABCD-EFGH',
    );
    const form = view.getByRole('button', { name: 'Sign in' }).closest('form');

    if (!(form instanceof HTMLFormElement)) throw new Error('Sign-in form was not rendered');

    await fireEvent.submit(form);

    await waitFor(() =>
      expect(goto).toHaveBeenCalledWith('/device?user_code=ABCD-EFGH', { replaceState: true }),
    );
  });

  it('ignores an off-site return URL', async () => {
    authenticate.mockResolvedValue(true);
    const view = await loadPage(
      null,
      'http://localhost/sign-in?return_to=%2F%2Fevil.example%2Fphish',
    );
    const form = view.getByRole('button', { name: 'Sign in' }).closest('form');

    if (!(form instanceof HTMLFormElement)) throw new Error('Sign-in form was not rendered');

    await fireEvent.submit(form);

    await waitFor(() => expect(goto).toHaveBeenCalledWith('/', { replaceState: true }));
  });
});
