export async function fetchGeometryPreview(
  repoId: string,
  file: { path: string; revision: string },
  limits: { contentType: string; min: number; max: number },
  signal: AbortSignal,
): Promise<
  | { bytes: ArrayBuffer }
  | { reason: 'too-large' | 'unavailable' | 'limits' | 'incomplete' }
> {
  const query = new URLSearchParams({
    path: file.path,
    revision: file.revision,
  });
  const response = await fetch(
    `/api/v1/repos/${encodeURIComponent(repoId)}/glb-preview?${query}`,
    {
      signal,
      redirect: 'error',
      credentials: 'same-origin',
      cache: 'no-store',
    },
  );
  if (
    !response.ok ||
    response.headers.get('content-type') !== limits.contentType ||
    !response.body
  ) {
    return { reason: response.status === 413 ? 'too-large' : 'unavailable' };
  }
  const body = response.body.getReader();
  const expected = Number(response.headers.get('Content-Length'));
  if (
    !Number.isSafeInteger(expected) ||
    expected < limits.min ||
    expected > limits.max
  ) {
    await body.cancel();
    return { reason: 'limits' };
  }
  const data = new Uint8Array(expected);
  let offset = 0;
  for (;;) {
    const { value, done } = await body.read();
    if (done) break;
    if (offset + value.length > expected) {
      await body.cancel();
      return { reason: 'limits' };
    }
    data.set(value, offset);
    offset += value.length;
  }
  return offset === expected
    ? { bytes: data.buffer }
    : { reason: 'incomplete' };
}
