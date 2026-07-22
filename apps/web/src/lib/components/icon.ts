export const iconNames = [
  'arrow-left',
  'arrow-right',
  'check',
  'close',
  'file-text',
  'folder',
  'home',
  'plus',
  'search',
  'settings',
] as const;
export type IconName = (typeof iconNames)[number];
