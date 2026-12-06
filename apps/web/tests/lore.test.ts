import { describe, expect, it } from 'vitest';

import {
  buildLoreCloneCommand,
  buildLoreLoginCommand,
  loreSchemeFromRemote,
  resolveLoreAuthUrl,
} from '../src/lib/lore';

describe('loreSchemeFromRemote', () => {
  it('keeps the lores scheme for encrypted remotes', () => {
    expect(loreSchemeFromRemote('lores://lore.example.com/alice/repo')).toBe(
      'lores',
    );
  });

  it('uses lore for plain or malformed remotes', () => {
    expect(loreSchemeFromRemote('lore://lore.example.com:41337/alice/repo')).toBe(
      'lore',
    );
    expect(loreSchemeFromRemote('not a url')).toBe('lore');
  });
});

describe('resolveLoreAuthUrl', () => {
  it('prefers the API auth URL', () => {
    expect(
      resolveLoreAuthUrl('https://auth.example.com', 'https://code.example.com'),
    ).toBe('https://auth.example.com');
  });

  it('falls back to the browser origin when the API omits auth_url', () => {
    expect(resolveLoreAuthUrl(undefined, 'https://code.example.com')).toBe(
      'https://code.example.com',
    );
  });

  it('returns null instead of inventing a localhost URL', () => {
    expect(resolveLoreAuthUrl(undefined, null)).toBeNull();
    expect(resolveLoreAuthUrl(undefined, 'null')).toBeNull();
    expect(resolveLoreAuthUrl('   ', 'file:///tmp/index.html')).toBeNull();
  });
});

describe('lore commands', () => {
  const remoteUrl = 'lore://lore.example.com:41337/alice/repo';

  it('builds a login command that keeps the token in LORE_TOKEN', () => {
    expect(
      buildLoreLoginCommand('sl_secret', remoteUrl, 'https://auth.example.com'),
    ).toBe(
      "LORE_TOKEN='sl_secret' lore auth login lore://lore.example.com:41337/alice/repo --token-type lore --auth-url 'https://auth.example.com'",
    );
  });

  it('omits --auth-url only when no auth URL is known', () => {
    expect(buildLoreLoginCommand('sl_secret', remoteUrl, null)).toBe(
      "LORE_TOKEN='sl_secret' lore auth login lore://lore.example.com:41337/alice/repo --token-type lore",
    );
  });

  it('escapes single quotes in the token', () => {
    expect(buildLoreLoginCommand("a'b", remoteUrl, null)).toContain(
      "LORE_TOKEN='a'\\''b'",
    );
  });

  it('builds the clone command from the API remote', () => {
    expect(buildLoreCloneCommand(remoteUrl)).toBe(`lore clone ${remoteUrl}`);
  });
});
