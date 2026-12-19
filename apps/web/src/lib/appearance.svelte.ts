import type { Appearance } from './api/auth';
import { authState } from './auth.svelte';
import { instanceInfo } from './instance-info.svelte';
import { builtins, defaults, sourceLab, themeTokens } from './themes';

export const colorSchemes = [
  { value: '', label: 'Instance default' },
  { value: 'system', label: 'System' },
  { value: 'light', label: 'Light' },
  { value: 'dark', label: 'Dark' },
] as const satisfies ReadonlyArray<{ value: Appearance['scheme']; label: string }>;

const guestKey = 'sourcelab.guest.color-scheme';
let guestScheme = $state<Appearance['scheme']>('');

function parseScheme(value: string | null): Appearance['scheme'] {
  return colorSchemes.find((option) => option.value === value)?.value ?? '';
}

// A guest preference belongs to this browser, not a user account.
export function observeGuestScheme() {
  const read = () => {
    try {
      guestScheme = parseScheme(localStorage.getItem(guestKey));
    } catch {
      // Storage can be disabled. The current page can still switch schemes.
    }
  };
  read();
  const changed = (event: StorageEvent) => {
    if (event.key === guestKey || event.key === null) read();
  };
  window.addEventListener('storage', changed);
  return () => window.removeEventListener('storage', changed);
}

export function setGuestScheme(value: string) {
  if (!appearancePolicy().guest) return;
  guestScheme = parseScheme(value);
  try {
    if (guestScheme) localStorage.setItem(guestKey, guestScheme);
    else localStorage.removeItem(guestKey);
  } catch {
    // The local selection remains usable for this visit.
  }
}

export function appearancePolicy() {
  const catalog = instanceInfo.themes ?? defaults;
  const motion = instanceInfo.motion ?? { level: 'full', override: true };
  const allowed = [...builtins, ...catalog.custom].filter((t) =>
    catalog.enabled.includes(t.id),
  );
  const user = authState.user?.appearance;
  const selectable = instanceInfo.receivedPolicy && !catalog.enforced;
  const personal = selectable && authState.isAuthenticated;
  const guest = selectable && authState.status === 'anonymous';
  const animated =
    instanceInfo.receivedPolicy &&
    authState.isAuthenticated &&
    motion.override &&
    motion.level !== 'disabled';
  const theme =
    personal && allowed.some((t) => t.id === user?.theme)
      ? (user?.theme ?? '')
      : '';
  const scheme = personal ? (user?.scheme ?? '') : guest ? guestScheme : '';
  const movement = animated ? (user?.motion ?? '') : '';
  const active =
    allowed.find((t) => t.id === (theme || catalog.default)) ?? sourceLab;
  return {
    allowed,
    personal,
    guest,
    animated,
    active,
    motion,
    theme,
    scheme,
    movement,
  };
}

export function applyAppearance() {
  const { active, motion, scheme, movement } = appearancePolicy();
  const root = document.documentElement;
  root.dataset.theme = scheme || instanceInfo.colorScheme;
  root.dataset.motion = movement || motion.level;
  for (const [key, value] of Object.entries(themeTokens(active)))
    root.style.setProperty('--' + key, value);
}
