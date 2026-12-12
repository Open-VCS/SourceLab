// Read dimensions before handing bounded image bytes to the browser decoder.
// Only single-frame PNG and ordinary baseline/progressive JPEG previews belong here.
function thumbnailDimensions(image, mime) {
  const view = new DataView(image.buffer, image.byteOffset, image.byteLength);
  if (mime === 'image/png') {
    if (view.byteLength < 45 || view.getUint32(0) !== 0x89504e47 || view.getUint32(4) !== 0x0d0a1a0a ||
      view.getUint32(8) !== 13 || view.getUint32(12) !== 0x49484452) return null;
    const width = view.getUint32(16);
    const height = view.getUint32(20);
    let offset = 33;
    while (offset + 12 <= view.byteLength) {
      const length = view.getUint32(offset);
      const type = view.getUint32(offset + 4);
      const next = offset + 12 + length;
      if (next > view.byteLength || type === 0x6163544c || type === 0x49484452) return null;
      if (type === 0x49454e44) return length === 0 && next === view.byteLength ? [width, height] : null;
      offset = next;
    }
  }
  if (mime === 'image/jpeg' && view.byteLength >= 13 && view.getUint16(0) === 0xffd8 &&
    view.getUint16(view.byteLength - 2) === 0xffd9) {
    let offset = 2;
    while (offset + 4 <= view.byteLength && image[offset] === 0xff) {
      while (image[offset] === 0xff) offset++;
      const marker = image[offset++];
      if (offset + 2 > view.byteLength || !marker || marker === 0xda || marker === 0xd9) break;
      const length = view.getUint16(offset);
      if (length < 2 || offset + length > view.byteLength) break;
      if ([0xc0, 0xc1, 0xc2].includes(marker) && length >= 8) {
        return [view.getUint16(offset + 5), view.getUint16(offset + 3)];
      }
      offset += length;
    }
  }
  return null;
}

// No requests originate in this worker. The page transfers exact authorized
// file bytes and the built module. VersionLab serves this worker with no network.
globalThis.addEventListener('message', async ({ data }) => {
  try {
    const { asset, wasm, includeProperties, includeGraphs, includeThumbnail } = data;
    if (!(asset instanceof ArrayBuffer) || asset.byteLength < 4 || asset.byteLength > 4 * 1024 * 1024 ||
      !(wasm instanceof ArrayBuffer) || wasm.byteLength > 512 * 1024) throw Error();
    const compiled = await WebAssembly.compile(wasm);
    if (WebAssembly.Module.imports(compiled).length !== 0) throw Error();
    const { exports: runtime } = await WebAssembly.instantiate(compiled, {});
    const start = runtime.prepare(asset.byteLength);
    if (start <= 0) throw Error();
    new Uint8Array(runtime.memory.buffer, start, asset.byteLength).set(new Uint8Array(asset));
    const size = runtime.inspect_package((includeProperties === true ? 1 : 0) | (includeGraphs === true ? 2 : 0) | (includeThumbnail === true ? 4 : 0));
    if (size <= 0 || size > 128 * 1024 || runtime.memory.buffer.byteLength > 32 * 1024 * 1024) throw Error();
    const result = new Uint8Array(runtime.memory.buffer, runtime.result_pointer(), size);
    const value = JSON.parse(new TextDecoder().decode(result));
    const assetPreview = value.texture ?? value.blueprint;
    const meta = assetPreview?.thumbnail;
    const length = meta && runtime.thumbnail_size();
    if (length > 0 && length <= 256 * 1024 && meta.width > 0 && meta.width <= 512 &&
      meta.height > 0 && meta.height <= 512) {
      const preview = new Uint8Array(runtime.memory.buffer, runtime.thumbnail_pointer(), length);
      const dimensions = thumbnailDimensions(preview, meta.mime);
      if (dimensions?.[0] === meta.width && dimensions[1] === meta.height) {
        const image = preview.slice().buffer;
        globalThis.postMessage({ ok: true, value, image }, [image]);
        return;
      }
    }
    if (value.blueprint) delete value.blueprint;
    else if (meta) delete assetPreview.thumbnail;
    globalThis.postMessage({ ok: true, value });
  } catch {
    globalThis.postMessage({ ok: false });
  }
}, { once: true });
