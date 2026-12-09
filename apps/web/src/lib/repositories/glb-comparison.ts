import { isViewpoint } from '$lib/glb-viewpoint.mjs';

export type Viewpoint = [number, number, number];
export type GeometryFacts = {
  vertices: number;
  triangles: number;
  bounds: [number, number, number];
};
export type GeometryView = {
  facts: GeometryFacts;
  setViewpoint: (position: Viewpoint) => void;
};

export function geometryFacts(value: unknown): GeometryFacts | undefined {
  const boundedCount = (n: unknown): n is number =>
    typeof n === 'number' && Number.isInteger(n) && n > 0 && n <= 100_000;
  if (typeof value !== 'object' || !value) return;
  const geometry = value as Record<string, unknown>;
  const { vertices, triangles, bounds } = geometry;
  if (!boundedCount(vertices) || !boundedCount(triangles) ||
      !Array.isArray(bounds) || bounds.length !== 3 ||
      !bounds.every((n) => typeof n === 'number' && Number.isFinite(n) && n >= 0 && n <= 100_000_000)) return;
  return { vertices, triangles, bounds: [bounds[0], bounds[1], bounds[2]] };
}

export function geometryViewpoint(value: unknown): Viewpoint | undefined {
  return isViewpoint(value) ? value : undefined;
}
