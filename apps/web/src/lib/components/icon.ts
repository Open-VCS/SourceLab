export const iconNames = [
  'arrow-left',
  'arrow-right',
  'check',
  'chevron-down',
  'close',
  'copy',
  'download',
  'file-text',
  'folder',
  'home',
  'plus',
  'search',
  'settings',
] as const;
export type IconName = (typeof iconNames)[number];
