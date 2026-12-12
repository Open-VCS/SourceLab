import { cleanup, fireEvent, render, waitFor } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

const goto = vi.fn(() => Promise.resolve());
const initialiseAuth = vi.fn();
const fetchDeviceAuthorization = vi.fn();
const approveDevice = vi.fn();
const denyDevice = vi.fn();

let authStatus: 'loading' | 'authenticated' | 'anonymous' = 'authenticated';
const pageState = { url: new URL('http://localhost/device?user_code=ABCD-EFGH') };

const authorization = {
  user_code: 'ABCD-EFGH',
  client_id: 'versionlab',
  scopes: ['lore:read', 'lore:write'] as ('lore:read' | 'lore:write')[],
  status: 'pending' as const,
  expires_at: '2026-12-06T13:00:00Z',
};

vi.doMock('$app/navigation', () => ({ goto }));
vi.doMock('$app/state', () => ({ page: pageState }));
vi.doMock('$lib/auth.svelte', () => ({
  authState: {
    get status() {
      return authStatus;
    },
    get isAuthenticated() {
      return authStatus === 'authenticated';
    },
    get isLoading() {
      return authStatus === 'loading';
    },
    user: null,
    error: null,
  },
  initialiseAuth,
}));
vi.doMock('$lib/api/lore', () => ({
  fetchDeviceAuthorization,
  approveDevice,
  denyDevice,
}));

const deviceImport = import('../src/routes/device/+page.svelte');

const loadPage = async (url = 'http://localhost/device?user_code=ABCD-EFGH') => {
  pageState.url = new URL(url);
  const { default: DevicePage } = await deviceImport;
  return render(DevicePage);
};

beforeEach(() => {
  authStatus = 'authenticated';
  fetchDeviceAuthorization.mockReset();
  approveDevice.mockReset();
  denyDevice.mockReset();
  goto.mockClear();
  initialiseAuth.mockClear();
  fetchDeviceAuthorization.mockResolvedValue({ ...authorization });
  approveDevice.mockResolvedValue({ user_code: 'ABCD-EFGH', status: 'approved' });
  denyDevice.mockResolvedValue({ user_code: 'ABCD-EFGH', status: 'denied' });
});

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
  vi.doUnmock('$app/navigation');
  vi.doUnmock('$app/state');
  vi.doUnmock('$lib/auth.svelte');
  vi.doUnmock('$lib/api/lore');
});

describe('device approval page', () => {
  it('shows the verification code and requested scopes', async () => {
    const view = await loadPage();

    await waitFor(() => expect(fetchDeviceAuthorization).toHaveBeenCalledWith('ABCD-EFGH'));
    expect(await view.findByText('ABCD-EFGH')).toBeTruthy();
    expect(view.getByText('Read repositories and their metadata')).toBeTruthy();
    expect(view.getByText('Read and write repository content')).toBeTruthy();
    expect(view.getByRole('button', { name: 'Approve device' })).toBeTruthy();
    expect(view.getByRole('button', { name: 'Deny' })).toBeTruthy();
  });

  it('approves the device and reports success', async () => {
    const view = await loadPage();
    const approve = await view.findByRole('button', { name: 'Approve device' });

    await fireEvent.click(approve);

    await waitFor(() => expect(approveDevice).toHaveBeenCalledWith('ABCD-EFGH'));
    expect(await view.findByText('Device approved')).toBeTruthy();
    expect(view.queryByRole('button', { name: 'Approve device' })).toBeNull();
  });

  it('denies the device and reports the closed request', async () => {
    const view = await loadPage();
    const deny = await view.findByRole('button', { name: 'Deny' });

    await fireEvent.click(deny);

    await waitFor(() => expect(denyDevice).toHaveBeenCalledWith('ABCD-EFGH'));
    expect(await view.findByText('Request closed')).toBeTruthy();
    expect(view.getByText(/This request was denied/)).toBeTruthy();
  });

  it('disables both actions while a decision is pending', async () => {
    let resolveApproval: (value: { user_code: string; status: 'approved' }) => void = () => undefined;
    approveDevice.mockImplementation(
      () => new Promise((resolve) => {
        resolveApproval = resolve;
      }),
    );
    const view = await loadPage();
    const approve = await view.findByRole('button', { name: 'Approve device' });

    await fireEvent.click(approve);

    const busy = view.getByRole('button', { name: 'Approving…' });
    expect(busy.hasAttribute('disabled')).toBe(true);
    expect(view.getByRole('button', { name: 'Deny' }).hasAttribute('disabled')).toBe(true);
    resolveApproval({ user_code: 'ABCD-EFGH', status: 'approved' });
  });

  it('shows an expired-code error without offering approval', async () => {
    fetchDeviceAuthorization.mockRejectedValue(new Error('device code has expired'));
    const view = await loadPage();

    const alert = await view.findByRole('alert');
    expect(alert.textContent).toContain('device code has expired');
    expect(view.queryByRole('button', { name: 'Approve device' })).toBeNull();
  });

  it('shows an invalid-code error', async () => {
    fetchDeviceAuthorization.mockRejectedValue(new Error('device code not found'));
    const view = await loadPage();

    const alert = await view.findByRole('alert');
    expect(alert.textContent).toContain('device code not found');
    expect(view.queryByRole('button', { name: 'Deny' })).toBeNull();
  });

  it('redirects anonymous users to sign in with a return URL', async () => {
    authStatus = 'anonymous';
    await loadPage();

    await waitFor(() =>
      expect(goto).toHaveBeenCalledWith(
        '/sign-in?return_to=%2Fdevice%3Fuser_code%3DABCD-EFGH',
        { replaceState: true },
      ),
    );
    expect(fetchDeviceAuthorization).not.toHaveBeenCalled();
  });

  it('explains when the link has no code', async () => {
    const view = await loadPage('http://localhost/device');

    expect(await view.findByText(/missing a verification code/i)).toBeTruthy();
    expect(fetchDeviceAuthorization).not.toHaveBeenCalled();
  });

  it('renders an already-approved request without action buttons', async () => {
    fetchDeviceAuthorization.mockResolvedValue({ ...authorization, status: 'approved' });
    const view = await loadPage();

    expect(await view.findByText('Device approved')).toBeTruthy();
    expect(view.queryByRole('button', { name: 'Approve device' })).toBeNull();
    expect(view.queryByRole('button', { name: 'Deny' })).toBeNull();
  });

  it('keeps the actions available after a failed decision', async () => {
    approveDevice.mockRejectedValue(new Error('device code has expired'));
    const view = await loadPage();
    const approve = await view.findByRole('button', { name: 'Approve device' });

    await fireEvent.click(approve);

    const alert = await view.findByRole('alert');
    expect(alert.textContent).toContain('device code has expired');
    expect(view.getByRole('button', { name: 'Approve device' })).toBeTruthy();
  });
});
