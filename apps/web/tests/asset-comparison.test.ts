import { expect, it } from 'vitest';
import { glbSides, mediaSides, rasterSides } from '../src/lib/repositories/asset-comparison';
import { type CompareFile, mediaPreviewUrl } from '../src/lib/api/lore';

const fake = {
  path: 'new #1.PNG', previous_path: 'old.jpeg', action: 'move',
  binary: false, patch: '', additions: 0, deletions: 0,
} satisfies CompareFile;
const view = {
  repository_id: '00000000-0000-4000-8000-000000000042',
  base: 'a'.repeat(64), head: 'b'.repeat(64),
};

it('uses observed rename paths at the correct pins and never invents an old path', () => {
  const sides = rasterSides(fake, view);
  expect(sides?.before).toMatchObject({ path: 'old.jpeg', revision: view.base });
  expect(sides?.after).toMatchObject({ path: 'new #1.PNG', revision: view.head });
  const url = new URL(sides?.after?.src ?? '', 'https://example.test');
  expect(url.searchParams.get('path')).toBe('new #1.PNG');
  expect(url.searchParams.get('preview')).toBe('raster');
  expect(rasterSides({ ...fake, previous_path: undefined }, view)?.before).toBeUndefined();
});

it('uses just the present image for adds and deletes and refuses non-raster or imprecise pins', () => {
  const image = { ...fake, binary: true };
  const add = rasterSides({ ...image, action: 'add' }, view);
  const del = rasterSides({ ...image, action: 'delete' }, view);
  expect(add?.before).toBeUndefined();
  expect(add?.after?.revision).toBe(view.head);
  expect(del?.after).toBeUndefined();
  expect(del?.before?.revision).toBe(view.base);
  expect(rasterSides({ ...image, action: 'keep', path: 'untrusted.svg' }, view)).toBeUndefined();
  expect(rasterSides(image, { ...view, base: 'a'.repeat(12) })).toBeUndefined();
  expect(rasterSides({ ...fake, action: 'keep' }, view)).toBeUndefined();
});

it('pins WAV and WebM to the corresponding native paths and revisions', () => {
  const before = 'old clip #1.WAV';
  const after = 'new clip #2.WEBM';
  expect(mediaSides({ ...fake, previous_path: before, path: after }, view)).toEqual({
    repoId: view.repository_id,
    before: { path: before, revision: view.base },
    after: { path: after, revision: view.head },
  });
  const url = new URL(mediaPreviewUrl(view.repository_id, after, view.head), 'https://example.test');
  expect(url.searchParams.get('path')).toBe(after);
  expect(url.searchParams.get('revision')).toBe(view.head);
  expect(mediaSides({ ...fake, path: after, binary: true, action: 'add' }, view)?.before).toBeUndefined();
  expect(mediaSides({ ...fake, path: before, binary: true, action: 'delete' }, view)?.after).toBeUndefined();
  expect(mediaSides({ ...fake, binary: true, path: 'example.mp4' }, view)).toBeUndefined();
  expect(mediaSides({ ...fake, path: after }, { ...view, head: 'main' })).toBeUndefined();
  expect(mediaSides({ ...fake, path: after }, { ...view, base: '0'.repeat(64) })).toBeUndefined();
});

it('uses the old and new pinned GLB paths, never creating a missing side', () => {
  expect(glbSides({ ...fake, path: 'new.GLB', previous_path: 'old.glb' }, view)).toEqual({
    repoId: view.repository_id,
    before: { path: 'old.glb', revision: view.base },
    after: { path: 'new.GLB', revision: view.head },
  });
  const deleted = { ...fake, action: 'delete', path: 'old.glb', binary: true } satisfies CompareFile;
  expect(glbSides(deleted, view)?.after).toBeUndefined();
  expect(glbSides({ ...deleted, path: 'old.gltf' }, view)).toBeUndefined();
  expect(glbSides(deleted, { ...view, base: 'main' })).toBeUndefined();
});
