import { cleanup, fireEvent, render, waitFor } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';

import CodeDropdown from '../src/routes/[username]/[reponame]/CodeDropdown.svelte';

const remoteUrl = 'lore://example.test/alice/source-lab';

function getInputValue(input: HTMLElement): string {
  if (!(input instanceof HTMLInputElement)) throw new Error('Expected a clone text input');
  return input.value;
}

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  vi.useRealTimers();
});

describe('CodeDropdown', () => {
  it('opens from the Code button and closes with Escape', async () => {
    // Given a closed Code dropdown.
    const view = render(CodeDropdown, { loreRemoteUrl: remoteUrl });
    const codeButton = view.getByRole('button', { name: 'Code' });

    // When the Code button is clicked.
    await fireEvent.click(codeButton);

    // Then the clone menu is visible.
    expect(view.getByRole('region', { name: 'Clone with Lore' })).toBeTruthy();
    expect(codeButton.getAttribute('aria-expanded')).toBe('true');

    // When Escape is pressed on the window.
    await fireEvent.keyDown(window, { key: 'Escape' });

    // Then the clone menu is hidden.
    expect(view.queryByRole('region', { name: 'Clone with Lore' })).toBeNull();
    expect(codeButton.getAttribute('aria-expanded')).toBe('false');
  });

  it('shows the Lore URL in the URL tab', async () => {
    // Given an opened Code dropdown with a remote URL.
    const view = render(CodeDropdown, { loreRemoteUrl: remoteUrl });
    await fireEvent.click(view.getByRole('button', { name: 'Code' }));

    // When the URL tab is selected.
    const urlInput = view.getByRole('textbox');

    // Then the clone URL is displayed.
    expect(getInputValue(urlInput)).toBe(remoteUrl);
  });

  it('shows the Lore CLI command in the CLI tab', async () => {
    // Given an opened Code dropdown with a remote URL.
    const view = render(CodeDropdown, { loreRemoteUrl: remoteUrl });
    await fireEvent.click(view.getByRole('button', { name: 'Code' }));

    // When the Lore CLI tab is selected.
    await fireEvent.click(view.getByRole('tab', { name: 'Lore CLI' }));

    // Then the Lore clone command is displayed.
    expect(
      getInputValue(view.getByRole('textbox')),
    ).toBe(`lore clone ${remoteUrl}`);
  });

  it('shows the advertised lore scheme and a Preferences login hint', async () => {
    // Given an opened Code dropdown with a plain Lore remote.
    const view = render(CodeDropdown, { loreRemoteUrl: remoteUrl });
    await fireEvent.click(view.getByRole('button', { name: 'Code' }));

    // Then the scheme comes from the API remote and the login hint links to Preferences.
    expect(view.getByText('lore://')).toBeTruthy();
    expect(
      view.getByRole('link', { name: 'Preferences' }).getAttribute('href'),
    ).toBe('/@me/preferences');
    expect(view.getByText(/personal access token/i)).toBeTruthy();
  });

  it('shows the secure lores scheme for an encrypted remote', async () => {
    // Given a remote advertised over the encrypted Lore transport.
    const secureRemote = 'lores://lore.example.test/alice/source-lab';
    const view = render(CodeDropdown, { loreRemoteUrl: secureRemote });
    await fireEvent.click(view.getByRole('button', { name: 'Code' }));

    // Then the secure scheme is displayed and the clone command keeps it.
    expect(view.getByText('lores://')).toBeTruthy();
    await fireEvent.click(view.getByRole('tab', { name: 'Lore CLI' }));
    expect(
      getInputValue(view.getByRole('textbox')),
    ).toBe(`lore clone ${secureRemote}`);
  });

  it('copies the Lore CLI command selected in the CLI tab', async () => {
    // Given an opened Code dropdown and a clipboard spy.
    const writeText = vi.fn<() => Promise<void>>().mockResolvedValue(undefined);
    vi.stubGlobal('navigator', { clipboard: { writeText } });
    const view = render(CodeDropdown, { loreRemoteUrl: remoteUrl });
    await fireEvent.click(view.getByRole('button', { name: 'Code' }));

    // When the Lore CLI tab and copy button are selected.
    await fireEvent.click(view.getByRole('tab', { name: 'Lore CLI' }));
    await fireEvent.click(
      view.getByRole('button', { name: 'Copy to clipboard' }),
    );

    // Then the Lore clone command is copied.
    await waitFor(() =>
      expect(writeText).toHaveBeenCalledWith(`lore clone ${remoteUrl}`),
    );
  });

  it('copies the active tab value and shows copied feedback', async () => {
    // Given an opened Code dropdown and a clipboard spy.
    const writeText = vi.fn<() => Promise<void>>().mockResolvedValue(undefined);
    vi.stubGlobal('navigator', { clipboard: { writeText } });
    vi.useFakeTimers();
    const view = render(CodeDropdown, { loreRemoteUrl: remoteUrl });
    await fireEvent.click(view.getByRole('button', { name: 'Code' }));

    // When the copy button is clicked.
    await fireEvent.click(
      view.getByRole('button', { name: 'Copy to clipboard' }),
    );

    // Then the active URL is copied and feedback is shown.
    expect(writeText).toHaveBeenCalledWith(remoteUrl);
    await vi.runAllTicks();
    expect(view.getByRole('button', { name: 'Copied' })).toBeTruthy();
    await vi.advanceTimersByTimeAsync(2000);
    expect(
      view.getByRole('button', { name: 'Copy to clipboard' }),
    ).toBeTruthy();
  });

  it('shows an unavailable message when the Lore URL is null', async () => {
    // Given no Lore remote URL.
    const view = render(CodeDropdown, { loreRemoteUrl: null });

    // When the Code button is clicked.
    await fireEvent.click(view.getByRole('button', { name: 'Code' }));

    // Then cloning is reported as unavailable and no tabs are shown.
    expect(view.getByText(/Lore remote URL is not available/i)).toBeTruthy();
    expect(view.queryByRole('tablist')).toBeNull();
  });

  it('switches tabs, selects the URL, and ignores clipboard failures', async () => {
    const writeText = vi
      .fn<() => Promise<void>>()
      .mockRejectedValue(new Error('denied'));
    vi.stubGlobal('navigator', { clipboard: { writeText } });
    const view = render(CodeDropdown, { loreRemoteUrl: remoteUrl });
    await fireEvent.click(view.getByRole('button', { name: 'Code' }));
    await fireEvent.click(view.getByRole('tab', { name: 'Lore CLI' }));
    expect(
      getInputValue(view.getByRole('textbox')),
    ).toBe(`lore clone ${remoteUrl}`);
    await fireEvent.click(view.getByRole('tab', { name: 'Lore URL' }));
    expect(
      getInputValue(view.getByRole('textbox')),
    ).toBe(remoteUrl);
    await fireEvent.click(
      view.getByRole('button', { name: 'Copy to clipboard' }),
    );
    await waitFor(() => expect(writeText).toHaveBeenCalledWith(remoteUrl));
  });
});
