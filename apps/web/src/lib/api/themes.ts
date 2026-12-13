import { z } from 'zod';

const hex = z.string().regex(/^#[0-9a-fA-F]{6}$/);
export const colors = z.strictObject({
  canvas: hex,
  surface: hex,
  ink: hex,
  muted: hex,
  line: hex,
  accent: hex,
  brand: hex,
  error: hex,
  success: hex,
});
export const ranges = {
  spacing: [80, 120],
  border: [1, 3],
  radius: [0, 24],
  shadow: [0, 50],
  opacity: [60, 100],
} as const;
function range([min, max]: readonly [number, number]) {
  return z.int().min(min).max(max);
}
export const themeSchema = z.strictObject({
  id: z.string().regex(/^custom-[a-z0-9-]{1,48}$/),
  name: z
    .string()
    .trim()
    .regex(/^[\p{L}\p{N} ._()-]{1,48}$/u),
  light: colors,
  dark: colors,
  font: z.enum(['jakarta', 'system', 'serif', 'mono']),
  spacing: range(ranges.spacing),
  border: range(ranges.border),
  radius: range(ranges.radius),
  shadow: range(ranges.shadow),
  opacity: range(ranges.opacity),
});
export const catalogSchema = z.strictObject({
  default: z.string(),
  enabled: z.array(z.string()).min(1),
  enforced: z.boolean(),
  custom: z.array(themeSchema).max(32),
});
export const motion = z.enum(['full', 'reduced', 'disabled']);
export type Theme = z.infer<typeof themeSchema>;
export type Catalog = z.infer<typeof catalogSchema>;
export type Palette = z.infer<typeof colors>;
