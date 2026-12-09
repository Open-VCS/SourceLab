export const maxGLBBytes = 8 * 1024 * 1024;
export const maxJSONBytes = 256 * 1024;
const cap = (condition) => {
  if (!condition) throw new Error('This GLB is outside the supported static geometry subset.');
};
const uint = (n, max) => Number.isSafeInteger(n) && n >= 0 && n <= max;
const list = (value, max) => { cap(Array.isArray(value) && value.length > 0 && value.length <= max); return value; };
const fields = (value, allowed) => {
  cap(value !== null && typeof value === 'object' && !Array.isArray(value));
  cap(Object.keys(value).every((key) => allowed.includes(key)));
};
const vector = (v, len) => cap(Array.isArray(v) && v.length === len && v.every((x) => Number.isFinite(x) && Math.abs(x) <= 10000));

// Admission only: inspect the fixed GLB envelope and its bounded JSON
// declarations. GLTFLoader, not this module, interprets the actual scene.
export function admitGLB(data) {
  cap(data instanceof ArrayBuffer && data.byteLength >= 32 && data.byteLength <= maxGLBBytes);
  const bytes = new DataView(data);
  const word = (n) => bytes.getUint32(n, true);
  cap(word(0) === 0x46546c67 && word(4) === 2 && word(8) === data.byteLength);
  const jsonSize = word(12);
  cap(jsonSize > 0 && uint(jsonSize, maxJSONBytes) && jsonSize % 4 === 0 && 28 + jsonSize <= data.byteLength);
  cap(word(16) === 0x4e4f534a);
  const binHeader = 20 + jsonSize;
  const binSize = word(binHeader);
  const start = binHeader + 8;
  cap(binSize > 0 && binSize % 4 === 0 && word(binHeader + 4) === 0x004e4942 && start + binSize === data.byteLength);
  const json = JSON.parse(new TextDecoder('utf-8', { fatal: true }).decode(new Uint8Array(data, 20, jsonSize)));
  fields(json, ['asset', 'scene', 'scenes', 'nodes', 'meshes', 'accessors', 'buffers', 'bufferViews']);
  fields(json.asset, ['version', 'generator', 'copyright', 'minVersion']);
  cap(json.asset.version === '2.0' && (!json.asset.minVersion || json.asset.minVersion === '2.0'));
  for (const key of ['generator', 'copyright']) cap(json.asset[key] === undefined || typeof json.asset[key] === 'string');
  const buffer = list(json.buffers, 1)[0];
  fields(buffer, ['byteLength']);
  cap(uint(buffer.byteLength, binSize) && buffer.byteLength > 0 && binSize - buffer.byteLength <= 3);
  const views = list(json.bufferViews, 192);
  for (const view of views) {
    fields(view, ['buffer', 'byteOffset', 'byteLength', 'target', 'name']);
    cap(view.buffer === 0 && uint(view.byteOffset ?? 0, buffer.byteLength) &&
      uint(view.byteLength, buffer.byteLength) && view.byteLength > 0 &&
      (view.byteOffset ?? 0) + view.byteLength <= buffer.byteLength &&
      (view.target === undefined || view.target === 34962 || view.target === 34963));
  }
  const accessors = list(json.accessors, 192);
  let accessorBytes = 0;
  const layouts = accessors.map((entry) => {
    fields(entry, ['bufferView', 'byteOffset', 'componentType', 'count', 'type', 'min', 'max', 'name']);
    cap(uint(entry.bufferView, views.length - 1) && uint(entry.count, 300000) && entry.count > 0);
    const isVector = entry.type === 'VEC3' && entry.componentType === 5126;
    const indexSize = new Map([[5121, 1], [5123, 2], [5125, 4]]).get(entry.componentType);
    cap(isVector || (indexSize !== undefined && entry.type === 'SCALAR'));
    const view = views[entry.bufferView];
    const offset = entry.byteOffset ?? 0;
    const stride = isVector ? 12 : indexSize;
    const length = entry.count * stride;
    const begin = (view.byteOffset ?? 0) + offset;
    cap(uint(offset, view.byteLength) && offset + length <= view.byteLength && begin % (isVector ? 4 : stride) === 0);
    accessorBytes += length;
    cap(accessorBytes <= 16 * 1024 * 1024);
    if (entry.min !== undefined) vector(entry.min, isVector ? 3 : 1);
    if (entry.max !== undefined) vector(entry.max, isVector ? 3 : 1);
    let maximum = 0;
    for (let i = 0; i < length; i += isVector ? 4 : stride) {
      const loc = start + begin + i;
      if (isVector) {
        const x = bytes.getFloat32(loc, true);
        cap(Number.isFinite(x) && Math.abs(x) <= 10000);
      } else {
        maximum = Math.max(maximum, stride === 1 ? bytes.getUint8(loc) : stride === 2 ? bytes.getUint16(loc, true) : word(loc));
      }
    }
    return { isVector, count: entry.count, maximum };
  });
  const meshes = list(json.meshes, 64);
  const meshCosts = meshes.map((mesh) => {
    fields(mesh, ['name', 'primitives']);
    let vertices = 0;
    let triangles = 0;
    const primitives = list(mesh.primitives, 16);
    for (const primitive of primitives) {
      fields(primitive, ['attributes', 'indices', 'mode']);
      cap(primitive.mode === undefined || primitive.mode === 4);
      fields(primitive.attributes, ['POSITION', 'NORMAL']);
      const { POSITION, NORMAL } = primitive.attributes;
      cap(uint(POSITION, layouts.length - 1) && layouts[POSITION].isVector);
      const position = layouts[POSITION];
      if (NORMAL !== undefined) cap(uint(NORMAL, layouts.length - 1) && layouts[NORMAL].isVector && layouts[NORMAL].count === position.count);
      let elements = position.count;
      if (primitive.indices !== undefined) {
        cap(uint(primitive.indices, layouts.length - 1));
        const indices = layouts[primitive.indices];
        cap(!indices.isVector && indices.maximum < position.count);
        elements = indices.count;
      }
      cap(elements % 3 === 0);
      vertices += position.count;
      triangles += elements / 3;
    }
    return { vertices, triangles, draws: primitives.length };
  });
  const scene = list(json.scenes, 1)[0];
  cap(json.scene === undefined || json.scene === 0);
  fields(scene, ['nodes', 'name']);
  const nodes = list(json.nodes, 128);
  for (const node of nodes) {
    fields(node, ['name', 'mesh', 'children', 'translation', 'rotation', 'scale']);
    for (const [key, length] of [['translation', 3], ['rotation', 4], ['scale', 3]]) {
      if (node[key] !== undefined) vector(node[key], length);
    }
    if (node.mesh !== undefined) cap(uint(node.mesh, meshes.length - 1));
  }
  let vertices = 0;
  let triangles = 0;
  let draws = 0;
  const seen = new Set();
  const visit = (index, depth) => {
    cap(depth <= 16 && uint(index, nodes.length - 1) && !seen.has(index));
    seen.add(index);
    const node = nodes[index];
    if (node.mesh !== undefined) {
      const cost = meshCosts[node.mesh];
      vertices += cost.vertices;
      triangles += cost.triangles;
      draws += cost.draws;
      cap(vertices <= 100000 && triangles <= 100000 && draws <= 64);
    }
    if (node.children !== undefined) for (const child of list(node.children, 128)) visit(child, depth + 1);
  };
  for (const root of list(scene.nodes, 128)) visit(root, 1);
  cap(seen.size === nodes.length && triangles > 0);
  return { vertices, triangles, draws };
}
