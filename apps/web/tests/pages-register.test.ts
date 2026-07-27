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
