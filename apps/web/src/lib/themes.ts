import type { Theme, Palette, Catalog } from './api/themes';

function palette(values: string): Palette {
  const [
    canvas = '',
    surface = '',
    ink = '',
    muted = '',
    line = '',
    accent = '',
    brand = '',
    error = '',
    success = '',
  ] = values.split(' ').map((v) => '#' + v);
  return { canvas, surface, ink, muted, line, accent, brand, error, success };
}
function preset(
  name: string,
  light: string,
  dark: string,
  radius: number,
  shadow: number,
  font: Theme['font'] = 'jakarta',
): Theme {
  return {
    id: name.toLowerCase(),
    name,
    light: palette(light),
    dark: palette(dark),
    font,
    spacing: 100,
    border: 1,
    radius,
    shadow,
    opacity: 76,
  };
}
export const sourceLab = preset(
  'SourceLab',
  'faf9f6 ffffff 191919 646460 e2e0da bd3908 ff6026 a02c37 216e39',
  '111113 19191c faf9f7 a19fa2 303033 ff895b ff6026 f07878 80d5a0',
  8,
  16,
);
export const builtins = [
  sourceLab,
  preset(
    'Graphite',
    'f3f4f5 ffffff 15171c 565e68 d6dade 343c4c 586478 b52130 146641',
    '151619 202126 f6f7fa b0b5bf 383b43 d5dcf1 b4bfd7 ff8989 73dfb6',
    4,
    10,
    'system',
  ),
  preset(
    'Midnight',
    'f3f5ff ffffff 151b3f 535d7e d7dcf3 4245bf 6366f1 b42858 006954',
    '080d21 111935 e9edff 9daace 293659 a1acff 858aff ff829f 52dfc6',
    12,
    26,
  ),
  preset(
    'Nord',
    'eceff4 ffffff 2e3440 4c566a cbd3df 306279 5e81ac 993e4c 436136',
    '2e3440 3b4252 eceff4 c1cadb 4c566a 88c0d0 81a1c1 ef929d a3be8c',
    6,
    12,
    'system',
  ),
  preset(
    'Dracula',
    'f8f5ff ffffff 282a36 635878 ded7eb 7138aa a262ec b02066 176437',
    '21222c 282a36 f8f8f2 b8b7d6 44475a bd93f9 ff79c6 ff7979 50fa7b',
    10,
    22,
  ),
  preset(
    'Forest',
    'f4f6ee fffffb 182e24 536859 d5dfd0 206045 34966a a53121 326522',
    '0f1a15 18271f e9f2df a5bcac 31483b 8ad8a2 59c895 ff907b b3da77',
    9,
    14,
  ),
];
export const defaults: Catalog = {
  default: 'sourcelab',
  enabled: builtins.map((t) => t.id),
  enforced: false,
  custom: [],
};
const fonts = {
  jakarta: 'Jakarta, system-ui, sans-serif',
  system: 'system-ui, sans-serif',
  serif: 'Georgia, serif',
  mono: 'ui-monospace, monospace',
};

function contrast(hex: string) {
  const [r = 0, g = 0, b = 0] = [1, 3, 5].map((index) => {
    const value = Number.parseInt(hex.slice(index, index + 2), 16) / 255;
    return value <= 0.04045 ? value / 12.92 : ((value + 0.055) / 1.055) ** 2.4;
  });
  return r * 0.2126 + g * 0.7152 + b * 0.0722 > 0.179 ? '#111111' : '#ffffff';
}

export function themeTokens(t: Theme) {
  const pair = (k: keyof Palette) => `light-dark(${t.light[k]},${t.dark[k]})`;
  const mix = (a: keyof Palette, b: keyof Palette, n: number) =>
    `color-mix(in srgb,${pair(a)} ${n}%,${pair(b)})`;
  const tokens: Record<string, string> = {
    'brand-ink': `light-dark(${contrast(t.light.brand)},${contrast(t.dark.brand)})`,
    'color-canvas': pair('canvas'),
    'color-surface-1': pair('surface'),
    'color-surface-2': mix('ink', 'surface', 3),
    'color-surface-3': mix('ink', 'surface', 7),
    'color-surface-selected': mix('accent', 'surface', 13),
    'color-ink-1': pair('ink'),
    'color-ink-2': mix('ink', 'muted', 42),
    'color-ink-3': pair('muted'),
    'color-ink-disabled': mix('muted', 'canvas', 80),
    'color-line-1': pair('line'),
    'color-line-2': mix('ink', 'line', 13),
    'color-signal-1': pair('accent'),
    'color-signal-2': mix('accent', 'ink', 78),
    'color-signal-subtle': mix('accent', 'surface', 20),
    'color-status-error': pair('error'),
    'color-status-info': pair('accent'),
    'color-diff-add': pair('success'),
    brand: pair('brand'),
    'font-ui': fonts[t.font],
    'radius-control': t.radius + 'px',
    'radius-panel': t.radius * 1.5 + 'px',
    'border-width': t.border + 'px',
    'glass-shadow': `rgb(0 0 0 / ${t.shadow}%)`,
    'glass-tint': `color-mix(in srgb,${pair('surface')} ${t.opacity}%,transparent)`,
    'glass-secondary': pair('ink'),
    'glass-accent': pair('accent'),
    'glass-edge': pair('line'),
    'glass-exposure': '1',
  };
  for (const n of [1, 2, 3, 4, 5, 6, 8, 10, 12, 16, 20])
    tokens['space-' + n] = (n * 4 * t.spacing) / 100 + 'px';
  return tokens;
}
export function themeStyle(theme: Theme) {
  return Object.entries(themeTokens(theme))
    .map(([key, value]) => `--${key}:${value}`)
    .join(';');
}
