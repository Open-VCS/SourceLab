import { OBJLoader } from 'three/addons/loaders/OBJLoader.js';
import { expect, test } from 'vitest';
import { admitOBJ, checkOBJScene, maxOBJBytes } from '../src/lib/obj-admission.mjs';

const bytes = (text) => Uint8Array.from(new TextEncoder().encode(text)).buffer;
const coords = 'v 0 0 0\nv 1 0 0\nv 0 1 0\n';
const triangle = `${coords}f 1 2 3\n`;
test('admits printable triangulated geometry and verifies maintained loader output', () => {
  const example = `# mesh\r\no Triangle\r\n${coords}vt 0 0\nvt 1 0\nvt 0 1\nvn 0 0 1\ns 1\nf -3/1/1 -2/2/1 -1/3/1 # same triangle\n`;
  const received = admitOBJ(bytes(example));
  expect(received.text).not.toContain('#');
  const scene = new OBJLoader().parse(received.text);
  try {
    expect(checkOBJScene(scene, received)).toEqual({ vertices: 3, triangles: 1, draws: 1 });
  } finally {
    scene.traverse((object) => {
      object.geometry?.dispose();
      object.material?.dispose();
    });
  }
});

test('material statements, curves, non-triangles and invalid numbers/indices are not admitted', () => {
  for (const rejected of [
    `mtllib fixture.mtl\n${triangle}`, `usemtl Plain\n${triangle}`, `${triangle}l 1 2\n`,
    `${coords}f 1 2 3 4\n`, `${coords}f 1 2 0\n`, `${coords}f 1 2 4\n`,
    `${coords}f -4 -2 -1\n`, `${coords}f 1 2 3/1\n`,
    `v 10001 1 1\n${triangle}`, `v 1e309 1 1\n${triangle}`, `v Infinity 0 0\n${triangle}`,
    triangle.replace('f 1 2 3', 'f 1 2 \\\n3'), coords, `#${'x'.repeat(512)}\n${triangle}`,
  ]) expect(() => admitOBJ(bytes(rejected))).toThrow();
});

test('input size, line count, and expanded geometry cannot overrun the bounded viewer', () => {
  expect(() => admitOBJ(new ArrayBuffer(maxOBJBytes + 1))).toThrow();
  expect(() => admitOBJ(bytes(`${'\n'.repeat(128_000)}${triangle}`))).toThrow();
  expect(() => admitOBJ(bytes(`${coords}${'f 1 2 3\n'.repeat(33_334)}`))).toThrow();
  expect(() => admitOBJ(bytes(`${'g mesh\n'.repeat(64)}${triangle}`))).toThrow();
});
