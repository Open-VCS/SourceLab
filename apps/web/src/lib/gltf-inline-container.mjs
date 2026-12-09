// This admission shim only normalizes the GLTF container. The shared
// admitGLB policy still vets the scene and Three.js decodes its geometry.
import { maxGLBBytes, maxJSONBytes } from './glb-admission.mjs';

const fail = () => { throw new Error('Only bounded glTF with one embedded geometry buffer is supported.'); };
const enc = new TextEncoder();
const mimeTokens = ['"data:application/octet-stream;base64,', '"data:application/gltf-buffer;base64,'];
const alphabet = 'ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/';

/** @param {ArrayBuffer} input */
export function inlineGLTFContainer(input) {
  if (!(input instanceof ArrayBuffer) || input.byteLength < 32 || input.byteLength > maxGLBBytes) fail();
  const source = new TextDecoder('utf-8', { fatal: true, ignoreBOM: true }).decode(input);
  const found = mimeTokens.map((token) => ({ token, at: source.indexOf(token) }))
    .filter(({ at }) => at >= 0).sort((a, b) => a.at - b.at)[0];
  if (!found) fail();
  const { at, token } = found;
  const start = at + token.length;
  const end = source.indexOf('"', start);
  if (end < 0 || source.length - (end + 1 - at) > maxJSONBytes) fail();

  // Strip the large literal before parsing, and use two different JSON
  // values to prove it occupied exactly buffers[0].uri rather than an
  // unrelated string or a field overwritten by a duplicate property.
  const before = source.slice(0, at);
  const after = source.slice(end + 1);
  const metadata = `${before}null${after}`;
  if (enc.encode(metadata).byteLength > maxJSONBytes) fail();
  const doc = JSON.parse(metadata);
  const other = JSON.parse(`${before}true${after}`);
  if (!Array.isArray(doc?.buffers) || doc.buffers.length !== 1 || doc.buffers[0]?.uri !== null ||
      !Array.isArray(other?.buffers) || other.buffers.length !== 1 || other.buffers[0]?.uri !== true) fail();

  const encoded = source.slice(start, end);
  if (!encoded.length || encoded.length % 4 !== 0 || !/^[A-Za-z0-9+/]+={0,2}$/.test(encoded)) fail();
  const padding = encoded.endsWith('==') ? 2 : encoded.endsWith('=') ? 1 : 0;
  if (padding && (alphabet.indexOf(encoded[encoded.length - 1 - padding]) & (padding === 2 ? 15 : 3))) fail();
  const length = encoded.length / 4 * 3 - padding;
  if (doc.buffers[0].byteLength !== length || length === 0) fail();
  delete doc.buffers[0].uri;
  const json = enc.encode(JSON.stringify(doc));
  if (json.byteLength > maxJSONBytes) fail();
  const align = (n) => Math.ceil(n / 4) * 4;
  const jsonSize = align(json.byteLength);
  const binSize = align(length);
  const total = 28 + jsonSize + binSize;
  if (total > maxGLBBytes) fail();
  const output = new Uint8Array(total);
  const header = new DataView(output.buffer);
  header.setUint32(0, 0x46546c67, true); // glTF
  header.setUint32(4, 2, true);
  header.setUint32(8, total, true);
  header.setUint32(12, jsonSize, true);
  header.setUint32(16, 0x4e4f534a, true); // JSON
  output.fill(0x20, 20, 20 + jsonSize);
  output.set(json, 20);
  header.setUint32(20 + jsonSize, binSize, true);
  header.setUint32(24 + jsonSize, 0x004e4942, true); // BIN
  const decoded = atob(encoded);
  if (decoded.length !== length) fail();
  for (let i = 0; i < length; i++) output[28 + jsonSize + i] = decoded.charCodeAt(i);
  return output.buffer;
}
