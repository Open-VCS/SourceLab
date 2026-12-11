import {
  AuthRequestError,
  fetchCurrentUser,
  login as apiLogin,
  register as apiRegister,
  logout as apiLogout,
  type UserProfile,
} from './api/auth';
import { ReadTimeoutError } from './api/read-deadline';

// ---------------------------------------------------------------------------
// Reactive auth state – Svelte 5 module-level runes
// ---------------------------------------------------------------------------

export type AuthStatus = 'loading' | 'authenticated' | 'anonymous';

let _user = $state<UserProfile | null>(null);
let _status = $state<AuthStatus>('loading');
let _error = $state<string | null>(null);
let _sessionCheckTimedOut = $state(false);
let _started = false;
let _needsFactor = $state(false);

export const authState = {
  get user(): UserProfile | null {
    return _user;
  },
  get status(): AuthStatus {
    return _status;
  },
  get needsSecondFactor(): boolean { return _needsFactor; },
  get error(): string | null {
    return _error;
  },
  get isAuthenticated(): boolean {
    return _status === 'authenticated';
  },
  /** Instance administrator flag as reported by `/api/v1/auth/me`. */
  get isAdmin(): boolean {
    return _user?.is_admin === true;
  },
  get sessionCheckTimedOut(): boolean {
    return _sessionCheckTimedOut;
  },
  get isLoading(): boolean {
    return _status === 'loading';
  },
};

// ---------------------------------------------------------------------------
// Actions
// ---------------------------------------------------------------------------

/** Probe the server on first use to resolve anonymous vs authenticated. */
export const initialiseAuth = (): void => {
  if (_started) return;
  _started = true;
  _status = 'loading';
  void probe();
};

const probe = async (): Promise<void> => {
  try {
    const user = await fetchCurrentUser();
    _user = user;
    _status = 'authenticated';
    _error = null;
    _sessionCheckTimedOut = false;
  } catch (cause) {
    _sessionCheckTimedOut = cause instanceof ReadTimeoutError;
    _user = null;
    _status = 'anonymous';
    _error = null;
  }
};

/** Accept the validated user returned by a successful same-origin sign-in. */
export function acceptAuthenticatedUser(user: UserProfile): void {
  _started = true;
  _user = user;
  _status = 'authenticated';
  _needsFactor = false;
  _error = null;
  _sessionCheckTimedOut = false;
}

export const authenticate = async (
  email: string,
  password: string,
  proof?: string,
): Promise<boolean> => {
  _error = null;
  try {
    const { user } = await (proof ? apiLogin(email, password, proof) : apiLogin(email, password));
    acceptAuthenticatedUser(user);
    return true;
  } catch (err: unknown) {
    if (err instanceof AuthRequestError && (err.code === 'mfa_required' || err.code === 'mfa_invalid')) {
      _needsFactor = true;
      _error = err.code === 'mfa_invalid' ? err.message : null;
    } else {
      _error = err instanceof Error ? err.message : 'Login failed';
    }
    return false;
  }
};

export const registerUser = async (
  username: string,
  email: string,
  password: string,
  inviteCode?: string,
): Promise<boolean> => {
  _error = null;
  try {
    const { user } = await (inviteCode ? apiRegister(username, email, password, inviteCode) : apiRegister(username, email, password));
    _user = user;
    _status = 'authenticated';
    _sessionCheckTimedOut = false;
    return true;
  } catch (err: unknown) {
    _error = err instanceof Error ? err.message : 'Registration failed';
    return false;
  }
};

export const signOut = async (): Promise<void> => {
  _error = null;
  try {
    await apiLogout();
  } finally {
    _user = null;
    _status = 'anonymous';
    _sessionCheckTimedOut = false;
  }
};

/** Apply the own-account response after the server rotates the web session. */
export const updateSignedInUser = (user: UserProfile): void => {
  if (_status === 'authenticated' && _user?.id === user.id) _user = user;
};
