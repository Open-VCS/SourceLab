import { rasterPreviewUrl, type CompareFile, type CompareResponse } from '$lib/api/lore';

export type PinnedAssetSide = { path: string; revision: string };
type Sides<T> = { before?: T; after?: T };
export type RasterSides = Sides<PinnedAssetSide & { src: string }>;
export type PinnedAssetSides = Sides<PinnedAssetSide> & { repoId: string };
export type MediaSides = PinnedAssetSides;
type ComparisonPins = Pick<CompareResponse, 'repository_id' | 'base' | 'head'>;

const raster = (path: string): boolean => /\.(png|jpe?g)$/i.test(path);
const revision = (value: string): boolean => /^[0-9a-f]{64}$/i.test(value) && /[1-9a-f]/i.test(value);

function pinnedSides<T>(
  file: CompareFile,
  compare: ComparisonPins | undefined,
  supports: (path: string) => boolean,
  side: (path: string, pin: string, repo: string) => T,
): Sides<T> | undefined {
  if (!compare?.repository_id || !revision(compare.base) || !revision(compare.head)) return;
  if (!file.binary && file.action !== 'move') return;
  const before = file.action === 'move' ? file.previous_path : file.path;
  const after = file.path;
  const sides: Sides<T> = {};
  if (file.action !== 'add' && before && supports(before)) sides.before = side(before, compare.base, compare.repository_id);
  if (file.action !== 'delete' && supports(after)) sides.after = side(after, compare.head, compare.repository_id);
  return sides.before || sides.after ? sides : undefined;
}

export function rasterSides(file: CompareFile, compare?: ComparisonPins): RasterSides | undefined {
  return pinnedSides(file, compare, raster, (path, pin, repo) => ({
    path, revision: pin, src: rasterPreviewUrl(repo, path, pin),
  }));
}

function filePreviewSides(file: CompareFile, compare: ComparisonPins | undefined, supports: (path: string) => boolean): PinnedAssetSides | undefined {
  if (!compare?.repository_id) return;
  const sides = pinnedSides(file, compare, supports, (path, pin) => ({ path, revision: pin }));
  return sides && { repoId: compare.repository_id, ...sides };
}

export function mediaSides(file: CompareFile, compare?: ComparisonPins): MediaSides | undefined {
  return filePreviewSides(file, compare, (path) => /\.(wav|webm)$/i.test(path));
}

export function glbSides(file: CompareFile, compare?: ComparisonPins): PinnedAssetSides | undefined {
  return filePreviewSides(file, compare, (path) => /\.glb$/i.test(path));
}

export function unrealSides(file: CompareFile, compare?: ComparisonPins): PinnedAssetSides | undefined {
  return filePreviewSides(file, compare, (path) => /\.(uasset|umap)$/i.test(path));
}
