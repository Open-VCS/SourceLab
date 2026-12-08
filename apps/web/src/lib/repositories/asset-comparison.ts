import { rasterPreviewUrl, type CompareFile, type CompareResponse } from '$lib/api/lore';

export type RasterSide = { path: string; revision: string; src: string };
export type RasterSides = { before?: RasterSide; after?: RasterSide };

const raster = (path: string): boolean => /\.(png|jpe?g)$/i.test(path);
const revision = (value: string): boolean => /^[0-9a-f]{64}$/i.test(value) && /[1-9a-f]/i.test(value);

export function rasterSides(file: CompareFile, compare?: Pick<CompareResponse, 'repository_id' | 'base' | 'head'>): RasterSides | undefined {
  if (!compare?.repository_id || !revision(compare.base) || !revision(compare.head)) return;
  if (!file.binary && file.action !== 'move') return;
  const repo = compare.repository_id;
  const before = file.action === 'move' ? file.previous_path : file.path;
  const after = file.path;
  const side = (path: string, pin: string): RasterSide => ({
    path, revision: pin, src: rasterPreviewUrl(repo, path, pin),
  });
  const images: RasterSides = {};
  if (file.action !== 'add' && before && raster(before)) images.before = side(before, compare.base);
  if (file.action !== 'delete' && raster(after)) images.after = side(after, compare.head);
  return images.before || images.after ? images : undefined;
}
