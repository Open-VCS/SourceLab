import { fireEvent, render, waitFor } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';

afterEach(() => {
  vi.clearAllMocks();
  vi.doUnmock('$app/navigation');
  vi.doUnmock('$app/paths');
  vi.doUnmock('$app/state');
  vi.doUnmock('$lib/auth.svelte');
  vi.doUnmock('$lib/api/create-repo');
  vi.doUnmock('$lib/api/projects');
});

const registerUser = vi.fn<() => Promise<boolean>>();
const goto = vi.fn(() => Promise.resolve());
const authState: {
  status: string;
  isAuthenticated: boolean;
  error: string | null;
} = {
  status: 'anonymous',
  isAuthenticated: false,
  error: null,
};

const loadPage = async (error: string | null = null) => {
  authState.error = error;
  vi.doMock('$app/navigation', () => ({ goto }));
  vi.doMock('$app/paths', () => ({ resolve: (path: string) => path }));
  vi.doMock('$app/state', () => ({}));
  vi.doMock('$lib/auth.svelte', () => ({
    authState,
    authenticate: vi.fn(),
    registerUser,
    initialiseAuth: vi.fn(),
  }));

  const { default: RegisterPage } = await import(
    '../src/routes/register/+page.svelte'
  );
  return render(RegisterPage);
};

describe('register page', () => {
  it('renders username, email, and password fields', async () => {
    const view = await loadPage();

    expect(view.getByLabelText('Username')).toBeTruthy();
    expect(view.getByLabelText('Email')).toBeTruthy();
    expect(view.getByLabelText('Password')).toBeTruthy();
    expect(view.getByRole('button', { name: 'Create account' })).toBeTruthy();
  });

  it('marks the form for password managers and disables mobile text mangling', async () => {
    const view = await loadPage();
    const username = view.getByLabelText('Username');
    const email = view.getByLabelText('Email');
    const password = view.getByLabelText('Password');

    // A generated password must be stored exactly as saved in the password
    // manager. Mobile keyboards and password-manager autofill can otherwise
    // change its case or spelling before it is submitted.
    expect(password.getAttribute('autocomplete')).toBe('new-password');
    expect(password.getAttribute('autocapitalize')).toBe('none');
    expect(password.getAttribute('autocorrect')).toBe('off');
    expect(password.getAttribute('spellcheck')).toBe('false');

    // Identifiers are matched case-insensitively by the backend, but keeping
    // the keyboard from changing them avoids surprising account values.
    expect(username.getAttribute('autocomplete')).toBe('username');
    expect(username.getAttribute('autocapitalize')).toBe('none');
    expect(username.getAttribute('autocorrect')).toBe('off');
    expect(username.getAttribute('spellcheck')).toBe('false');
    expect(email.getAttribute('autocomplete')).toBe('email');
    expect(email.getAttribute('autocapitalize')).toBe('none');
    expect(email.getAttribute('autocorrect')).toBe('off');
    expect(email.getAttribute('spellcheck')).toBe('false');
    expect(email.getAttribute('inputmode')).toBe('email');
  });

  it('registers the user and navigates to the dashboard on success', async () => {
    registerUser.mockResolvedValue(true);
    const view = await loadPage();
    const form = view
      .getByRole('button', { name: 'Create account' })
      .closest('form');

    if (!(form instanceof HTMLFormElement))
      throw new Error('Registration form was not rendered');

    await fireEvent.input(view.getByLabelText('Username'), {
      target: { value: 'alice' },
    });
    await fireEvent.input(view.getByLabelText('Email'), {
      target: { value: 'alice@example.com' },
    });
    await fireEvent.input(view.getByLabelText('Password'), {
      target: { value: 'correct horse battery staple' },
    });
    await fireEvent.submit(form);

    await waitFor(() =>
      expect(registerUser).toHaveBeenCalledWith(
        'alice',
        'alice@example.com',
        'correct horse battery staple',
      ),
    );
    await waitFor(() =>
      expect(goto).toHaveBeenCalledWith('/', { replaceState: true }),
    );
  });

  it('submits credentials that were filled without input events', async () => {
    // Password managers can set the DOM value directly without dispatching the
    // input events that `bind:value` listens for. The form must still submit
    // the password the user can see, exactly as generated.
    registerUser.mockResolvedValue(false);
    const view = await loadPage();
    const username = view.getByLabelText('Username') as HTMLInputElement;
    const email = view.getByLabelText('Email') as HTMLInputElement;
    const password = view.getByLabelText('Password') as HTMLInputElement;
    const form = view
      .getByRole('button', { name: 'Create account' })
      .closest('form');

    if (!(form instanceof HTMLFormElement))
      throw new Error('Registration form was not rendered');

    username.value = 'alice';
    email.value = 'alice@example.com';
    password.value = '  MiXeD-CaSe!$%^ 42  ';
    await fireEvent.submit(form);

    await waitFor(() =>
      expect(registerUser).toHaveBeenCalledWith(
        'alice',
        'alice@example.com',
        '  MiXeD-CaSe!$%^ 42  ',
      ),
    );
  });

  it('shows the registration error after a failed submission', async () => {
    registerUser.mockResolvedValue(false);
    const view = await loadPage('Registration failed');
    const form = view
      .getByRole('button', { name: 'Create account' })
      .closest('form');

    if (!(form instanceof HTMLFormElement))
      throw new Error('Registration form was not rendered');

    await fireEvent.submit(form);

    await waitFor(() =>
      expect(view.getByRole('alert').textContent).toContain(
        'Registration failed',
      ),
    );
  });

  it('redirects anonymous users from the new repository page', async () => {
    vi.doMock('$app/navigation', () => ({ goto }));
    vi.doMock('$lib/api/create-repo', () => ({ createRepository: vi.fn() }));
    vi.doMock('$lib/api/projects', () => ({
      fetchUserDefaultProject: vi.fn(),
    }));
    vi.doMock('$lib/auth.svelte', () => ({
      authState: { status: 'anonymous', isAuthenticated: false, user: null },
      initialiseAuth: vi.fn(),
    }));

    const { default: NewRepositoryPage } = await import(
      '../src/routes/repositories/new/+page.svelte'
    );
    render(NewRepositoryPage);
    await waitFor(() =>
      expect(goto).toHaveBeenCalledWith('/sign-in', { replaceState: true }),
    );
  });
});
