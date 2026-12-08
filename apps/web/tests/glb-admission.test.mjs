import { describe, expect, it } from 'vitest';
import { admitGLB } from '../src/lib/glb-admission.mjs';

function fixture(change = () => {}, modify = () => {}) {
  const json = {
    asset: { version: '2.0' },
    scenes: [{ nodes: [0] }],
    nodes: [{ mesh: 0 }],
    meshes: [{ primitives: [{ attributes: { POSITION: 0 } }] }],
    buffers: [{ byteLength: 36 }],
    bufferViews: [{ buffer: 0, byteLength: 36 }],
    accessors: [{ bufferView: 0, componentType: 5126, count: 3, type: 'VEC3' }],
  };
  change(json);
  const serialized = JSON.stringify(json);
  const meta = new TextEncoder().encode(serialized.padEnd(Math.ceil(serialized.length / 4) * 4));
  const data = new ArrayBuffer(meta.length + 28 + 36);
  const view = new DataView(data);
  view.setUint32(0, 0x46546c67, true);
  view.setUint32(4, 2, true);
  view.setUint32(8, data.byteLength, true);
  view.setUint32(12, meta.length, true);
  view.setUint32(16, 0x4e4f534a, true);
  new Uint8Array(data, 20, meta.length).set(meta);
  view.setUint32(20 + meta.length, 36, true);
  view.setUint32(24 + meta.length, 0x004e4942, true);
  new Float32Array(data, 28 + meta.length).set([-1, -1, 0, 1, -1, 0, 0, 1, 0]);
  modify(view, 28 + meta.length);
  return data;
}

describe('isolated static GLB admission', () => {
  it('accepts one finite triangle at the exact declared byte ranges', () => {
    expect(admitGLB(fixture())).toEqual({ vertices: 3, triangles: 1, draws: 1 });
  });

  it.each([
    (j) => { j.buffers[0].uri = '/inert.txt'; },
    (j) => { j.images = [{ bufferView: 0, mimeType: 'image/png' }]; },
    (j) => { j.extensionsUsed = ['KHR_draco_mesh_compression']; },
    (j) => { j.animations = []; },
    (j) => { j.accessors[0].sparse = {}; },
    (j) => { j.nodes[0].children = [0]; },
    (j) => { j.scenes[0].nodes = [0, 0]; },
    (j) => { j.accessors[0].count = 10000000; },
    (j) => { j.bufferViews[0].byteLength = 37; },
    (j) => { j.accessors[0].byteOffset = 1; },
    (j) => { j.meshes[0].primitives[0].mode = 5; },
  ])('rejects resource, transform, or allocation shapes outside the first supported subset', (change) => {
    expect(() => admitGLB(fixture(change))).toThrow();
  });

  it('rejects incorrect magic and non-finite coordinates', () => {
    expect(() => admitGLB(fixture(undefined, (v) => v.setUint32(0, 0)))).toThrow();
    expect(() => admitGLB(fixture(undefined, (v, offset) => v.setFloat32(offset, Infinity, true)))).toThrow();
  });
});
