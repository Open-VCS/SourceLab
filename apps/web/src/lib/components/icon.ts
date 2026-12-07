export const iconNames = [
  'arrow-left',
  'arrow-right',
  'branch',
  'check',
  'chevron-down',
  'close',
  'commit',
  'copy',
  'download',
  'file-text',
  'folder',
  'home',
  'plus',
  'search',
  'settings',
  'star',
] as const;
export type IconName = (typeof iconNames)[number];
