export const iconNames = ['arrow-right', 'check', 'close', 'plus', 'search', 'settings'] as const;
export type IconName = (typeof iconNames)[number];
