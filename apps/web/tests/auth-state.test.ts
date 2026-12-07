import { describe, expect, it, vi, afterEach } from 'vitest';

type AuthModule = typeof import('../src/lib/auth.svelte');

const resetAuth = (): Promise<AuthModule> => {
  vi.resetModules();
  return import('../src/lib/auth.svelte') as Promise<AuthModule>;
};

const aliceUser = {
  id: '550e8400-e29b-41d4-a716-446655440000',
  username: 'alice',
  email: 'alice@example.com',
};

const aliceAuthResponse = { user: aliceUser };

afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

describe('initialiseAuth', () => {
  it('probe success sets status to authenticated and populates user', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(new Response(JSON.stringify(aliceAuthResponse), { status: 200 })),
      ),
    );

    const { authState, initialiseAuth } = await resetAuth();

    expect(authState.status).toBe('loading');
    expect(authState.user).toBeNull();
    expect(authState.error).toBeNull();

    initialiseAuth();

    await vi.waitFor(() => {
      expect(authState.status).toBe('authenticated');
    });
    expect(authState.user).toEqual(aliceUser);
    expect(authState.isAdmin).toBe(false);
    expect(authState.error).toBeNull();
  });

  it('reports instance administrator status from the server flag', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          new Response(
            JSON.stringify({
              user: { ...aliceUser, is_admin: true },
            }),
            { status: 200 },
          ),
        ),
      ),
    );

    const { authState, initialiseAuth } = await resetAuth();
    initialiseAuth();

    await vi.waitFor(() => {
      expect(authState.status).toBe('authenticated');
    });
    expect(authState.isAdmin).toBe(true);
  });

  it('probe failure sets status to anonymous and clears user', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          new Response(JSON.stringify({ error: 'unauthorized' }), { status: 401 }),
        ),
      ),
    );

    const { authState, initialiseAuth } = await resetAuth();

    initialiseAuth();

    await vi.waitFor(() => {
      expect(authState.status).toBe('anonymous');
    });
    expect(authState.user).toBeNull();
    expect(authState.error).toBeNull();
  });

  it('is idempotent when called twice', async () => {
    const fetchMock = vi.fn(() =>
      Promise.resolve(new Response(JSON.stringify(aliceAuthResponse), { status: 200 })),
    );
    vi.stubGlobal('fetch', fetchMock);

    const { authState, initialiseAuth } = await resetAuth();

    initialiseAuth();
    await vi.waitFor(() => {
      expect(authState.status).toBe('authenticated');
    });
    expect(fetchMock).toHaveBeenCalledTimes(1);

    initialiseAuth();
    expect(fetchMock).toHaveBeenCalledTimes(1);
  });
});

describe('signOut', () => {
  it('resets user to null and status to anonymous', async () => {
    const fetchMock = vi.fn((url: string) => {
      if (url === '/api/v1/auth/logout') {
        return Promise.resolve(new Response(null, { status: 204 }));
      }
      return Promise.resolve(new Response(JSON.stringify(aliceAuthResponse), { status: 200 }));
    });
    vi.stubGlobal('fetch', fetchMock);

    const { authState, initialiseAuth, signOut } = await resetAuth();

    initialiseAuth();
    await vi.waitFor(() => {
      expect(authState.status).toBe('authenticated');
    });

    await signOut();

    expect(authState.user).toBeNull();
    expect(authState.status).toBe('anonymous');
    expect(authState.error).toBeNull();
  });
});

describe('registerUser', () => {
  it('success returns true, sets user and status to authenticated', async () => {
    const bobUser = {
      id: '550e8400-e29b-41d4-a716-446655440000',
      username: 'bob',
      email: 'bob@example.com',
    };
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(new Response(JSON.stringify({ user: bobUser }), { status: 200 })),
      ),
    );

    const { authState, registerUser } = await resetAuth();
    const result = await registerUser('bob', 'bob@example.com', 'pass1234');

    expect(result).toBe(true);
    expect(authState.user).toEqual(bobUser);
    expect(authState.status).toBe('authenticated');
    expect(authState.error).toBeNull();
  });
});

describe('authenticate', () => {
  it('success returns true, sets user and status to authenticated', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(new Response(JSON.stringify(aliceAuthResponse), { status: 200 })),
      ),
    );

    const { authState, authenticate } = await resetAuth();
    const result = await authenticate('alice@example.com', 'pass1234');

    expect(result).toBe(true);
    expect(authState.user).toEqual(aliceUser);
    expect(authState.status).toBe('authenticated');
    expect(authState.error).toBeNull();
  });
});
