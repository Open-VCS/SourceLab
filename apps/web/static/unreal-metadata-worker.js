// No requests originate in this worker. The page transfers exact authorized
// file bytes and the built module. SourceLab serves this worker with no network.
globalThis.addEventListener('message', async ({ data }) => {
  try {
    const { asset, wasm, includeProperties, includeGraphs } = data;
    if (!(asset instanceof ArrayBuffer) || asset.byteLength < 4 || asset.byteLength > 4 * 1024 * 1024 ||
      !(wasm instanceof ArrayBuffer) || wasm.byteLength > 512 * 1024) throw Error();
    const compiled = await WebAssembly.compile(wasm);
    if (WebAssembly.Module.imports(compiled).length !== 0) throw Error();
    const { exports: runtime } = await WebAssembly.instantiate(compiled, {});
    const start = runtime.prepare(asset.byteLength);
    if (start <= 0) throw Error();
    new Uint8Array(runtime.memory.buffer, start, asset.byteLength).set(new Uint8Array(asset));
    const size = runtime.inspect_package((includeProperties === true ? 1 : 0) | (includeGraphs === true ? 2 : 0));
    if (size <= 0 || size > 128 * 1024 || runtime.memory.buffer.byteLength > 32 * 1024 * 1024) throw Error();
    const result = new Uint8Array(runtime.memory.buffer, runtime.result_pointer(), size);
    globalThis.postMessage({ ok: true, value: JSON.parse(new TextDecoder().decode(result)) });
  } catch {
    globalThis.postMessage({ ok: false });
  }
}, { once: true });
