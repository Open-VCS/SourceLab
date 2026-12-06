export type LoreScheme = 'lore' | 'lores';

/** Returns the native Lore transport scheme advertised by a clone remote. */
export const loreSchemeFromRemote = (remoteUrl: string): LoreScheme => {
  try {
    return new URL(remoteUrl).protocol.toLowerCase() === 'lores:' ? 'lores' : 'lore';
  } catch {
    return 'lore';
  }
};

const shellQuote = (value: string): string => `'${value.replace(/'/g, `'\\''`)}'`;

/**
 * Chooses the auth URL advertised by the deployment. When the API omits it,
 * fall back to the origin the user is actually browsing (never a hardcoded
 * localhost default); return null when no trustworthy origin is available.
 */
export const resolveLoreAuthUrl = (
  authUrl: string | undefined,
  fallbackOrigin: string | null,
): string | null => {
  const explicit = authUrl?.trim();
  if (explicit) return explicit;

  const origin = fallbackOrigin?.trim();
  if (!origin || origin === 'null' || !/^https?:\/\//i.test(origin)) {
    return null;
  }
  return origin;
};

/**
 * Builds the native Lore login command. The token is supplied through
 * LORE_TOKEN so it is not part of the Lore process arguments.
 */
export const buildLoreLoginCommand = (
  token: string,
  remoteUrl: string,
  authUrl: string | null,
): string => {
  const parts = [
    `LORE_TOKEN=${shellQuote(token)}`,
    'lore auth login',
    remoteUrl,
    '--token-type lore',
  ];
  if (authUrl) {
    parts.push(`--auth-url ${shellQuote(authUrl)}`);
  }
  return parts.join(' ');
};

/** Builds the clone command shown alongside the PAT login instructions. */
export const buildLoreCloneCommand = (remoteUrl: string): string =>
  `lore clone ${remoteUrl}`;
