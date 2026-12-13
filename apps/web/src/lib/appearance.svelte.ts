import { authState } from './auth.svelte';
import { instanceInfo } from './instance-info.svelte';
import { builtins, defaults, sourceLab, themeTokens } from './themes';

export function appearancePolicy() {
  const catalog = instanceInfo.themes ?? defaults;
  const motion = instanceInfo.motion ?? { level: 'full', override: true };
  const allowed = [...builtins, ...catalog.custom].filter((t) =>
    catalog.enabled.includes(t.id),
  );
  const user = authState.user?.appearance;
  const personal =
    instanceInfo.receivedPolicy &&
    authState.isAuthenticated &&
    !catalog.enforced;
  const animated =
    instanceInfo.receivedPolicy &&
    authState.isAuthenticated &&
    motion.override &&
    motion.level !== 'disabled';
  const theme =
    personal && allowed.some((t) => t.id === user?.theme)
      ? (user?.theme ?? '')
      : '';
  const scheme = personal ? (user?.scheme ?? '') : '';
  const movement = animated ? (user?.motion ?? '') : '';
  const active =
    allowed.find((t) => t.id === (theme || catalog.default)) ?? sourceLab;
  return {
    allowed,
    personal,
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
