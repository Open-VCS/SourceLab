// Only admission and canonical whitespace/comments here. The maintained
// Three.js OBJLoader parses vertices, normals, UVs, and builds the scene.
export const maxOBJBytes = 4 * 1024 * 1024;
const maxLines = 128_000;
const maxLineLength = 512;
const maxVertices = 100_000;
const maxGroups = 64;
const number = /^[+-]?(?:[0-9]+(?:\.[0-9]*)?|\.[0-9]+)(?:[eE][+-]?[0-9]+)?$/;
const index = /^[+-]?[1-9][0-9]{0,5}$/;
const fail = () => { throw new Error('Only bounded, triangulated geometry-only OBJ is supported.'); };
const coordinate = (token) => token.length <= 32 && number.test(token) && Math.abs(Number(token)) <= 10_000;
const reference = (token, count) => index.test(token) && Math.abs(Number(token)) <= count;

function faceMode(token, vertices, texcoords, normals) {
  const parts = token.split('/');
  if (parts.length < 1 || parts.length > 3 || !reference(parts[0], vertices)) fail();
  if (parts.length === 1) return 'v';
  if (parts.length === 2 && reference(parts[1], texcoords)) return 'vt';
  if (parts.length === 3 && reference(parts[2], normals)) {
    if (parts[1] === '') return 'vn';
    if (reference(parts[1], texcoords)) return 'vtn';
  }
  fail();
}

/** @param {ArrayBuffer} input */
export function admitOBJ(input) {
  if (!(input instanceof ArrayBuffer) || input.byteLength === 0 || input.byteLength > maxOBJBytes) fail();
  const source = new TextDecoder('utf-8', { fatal: true }).decode(input);
  const clean = [];
  let vertices = 0;
  let texcoords = 0;
  let normals = 0;
  let triangles = 0;
  let groups = 0;
  let lineCount = 0;
  for (let start = 0; start < source.length;) {
    const newline = source.indexOf('\n', start);
    const end = newline < 0 ? source.length : newline;
    if (++lineCount > maxLines || end - start > maxLineLength) fail();
    const line = source.slice(start, end);
    start = end + 1;
    const comment = line.indexOf('#');
    const value = (comment < 0 ? line : line.slice(0, comment)).trim();
    if (!value) continue;
    if (value.includes('\\')) fail();
    const [command, ...fields] = value.split(/[ \t]+/);
    switch (command) {
      case 'v':
      case 'vn':
      case 'vt': {
        if (fields.length !== (command === 'vt' ? 2 : 3) || !fields.every(coordinate)) fail();
        if (command === 'v') vertices++;
        else if (command === 'vt') texcoords++;
        else normals++;
        if (vertices + texcoords + normals > maxVertices) fail();
        break;
      }
      case 'f': {
        if (fields.length !== 3 || ++triangles * 3 > maxVertices) fail();
        const modes = fields.map((token) => faceMode(token, vertices, texcoords, normals));
        if (modes[0] !== modes[1] || modes[0] !== modes[2]) fail();
        break;
      }
      case 'o':
      case 'g':
        if (++groups >= maxGroups || !fields.length || !/^[ -~]+$/.test(fields.join(' '))) fail();
        break;
      case 's':
        if (++groups >= maxGroups || fields.length !== 1 || !['0', '1', 'off', 'on'].includes(fields[0])) fail();
        break;
      default:
        // No material/texture statements, points, polylines, curves, external
        // resources, geometry commands we have not budgeted, or continuations.
        fail();
    }
    clean.push(`${command} ${fields.join(' ')}`);
  }
  if (!triangles) fail();
  return { text: clean.join('\n'), vertices: triangles * 3, triangles };
}

export function checkOBJScene(scene, expected) {
  let vertices = 0;
  let draws = 0;
  scene.traverse((object) => {
    if (object.isPoints || object.isLine) fail();
    if (!object.isMesh) return;
    const position = object.geometry.getAttribute('position');
    if (position?.itemSize !== 3 || position.count < 3 || position.count % 3 !== 0 ||
        object.geometry.index || ++draws > maxGroups) fail();
    vertices += position.count;
    if (vertices > expected.vertices) fail();
  });
  if (vertices !== expected.vertices || !draws) fail();
  return { vertices, triangles: expected.triangles, draws };
}
