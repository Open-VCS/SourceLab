import { expect, test } from 'vitest';
import { admitGLB, maxGLBBytes, maxJSONBytes } from '../src/lib/glb-admission.mjs';
import { inlineGLTFContainer } from '../src/lib/gltf-inline-container.mjs';

const encode = (doc) => Uint8Array.from(new TextEncoder().encode(JSON.stringify(doc))).buffer;
const fixture = () => {
  const points = new ArrayBuffer(36);
  const view = new DataView(points);
  [0, 0, 0, 1, 0, 0, 0, 1, 0].forEach((n, i) => { view.setFloat32(i * 4, n, true); });
  const data = btoa(String.fromCharCode(...new Uint8Array(points)));
  return {
    asset: { version: '2.0' }, scene: 0, scenes: [{ nodes: [0] }], nodes: [{ mesh: 0 }],
    meshes: [{ primitives: [{ attributes: { POSITION: 0 } }] }],
    buffers: [{ byteLength: points.byteLength, uri: `data:application/octet-stream;base64,${data}` }],
    bufferViews: [{ buffer: 0, byteLength: points.byteLength }],
    accessors: [{ bufferView: 0, count: 3, componentType: 5126, type: 'VEC3' }],
  };
};

test('normalizes one embedded glTF buffer and passes the existing static geometry admission', () => {
  const doc = fixture();
  expect(admitGLB(inlineGLTFContainer(encode(doc)))).toEqual({ vertices: 3, triangles: 1, draws: 1 });
  doc.buffers[0].uri = doc.buffers[0].uri.replace('octet-stream', 'gltf-buffer');
  expect(admitGLB(inlineGLTFContainer(encode(doc))).triangles).toBe(1);
});

test('rejects external, misplaced, mismatched, noncanonical and excessive input', () => {
  const initial = fixture();
  const external = { ...initial, buffers: [{ byteLength: 36, uri: 'https://example.invalid/mesh.bin' }] };
  const misplaced = { ...external, asset: { version: '2.0', generator: initial.buffers[0].uri } };
  const mismatch = { ...initial, buffers: [{ ...initial.buffers[0], byteLength: 44 }] };
  const noncanonical = { ...initial, buffers: [{ byteLength: 1, uri: 'data:application/octet-stream;base64,YR==' }] };
  const excessive = { ...initial, asset: { version: '2.0', generator: 'x'.repeat(maxJSONBytes) } };
  for (const invalid of [external, misplaced, mismatch, noncanonical, excessive]) {
    expect(() => inlineGLTFContainer(encode(invalid))).toThrow();
  }
  expect(() => inlineGLTFContainer(new ArrayBuffer(maxGLBBytes + 1))).toThrow();
});

test('the normalized container cannot widen static admission to textures or extensions', () => {
  const initial = fixture();
  for (const unsupported of [
    { ...initial, images: [{ uri: '/external-image.png' }] },
    { ...initial, extensionsUsed: ['KHR_draco_mesh_compression'] },
  ]) expect(() => admitGLB(inlineGLTFContainer(encode(unsupported)))).toThrow();
});
