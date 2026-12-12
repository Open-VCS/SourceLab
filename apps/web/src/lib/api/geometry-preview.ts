import { requestResponse } from './request';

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
  const response = await requestResponse(
    `/api/v1/repos/${encodeURIComponent(repoId)}/glb-preview?${query}`,
    {
      signal,
      redirect: 'error',
      credentials: 'same-origin',
      cache: 'no-store',
      // The preview is binary; never advertise a JSON request body.
      jsonContentType: false,
    },
  );
  if (
    !response.ok ||
    response.headers.get('content-type') !== limits.contentType ||
    !response.body
  ) {
    return { reason: response.status === 413 ? 'too-large' : 'unavailable' };
  }
  const reader = response.body.getReader();
  try {
    const expected = Number(response.headers.get('Content-Length'));
    if (
      !Number.isSafeInteger(expected) ||
      expected < limits.min ||
      expected > limits.max
    ) {
      await reader.cancel();
      return { reason: 'limits' };
    }
    const data = new Uint8Array(expected);
    let offset = 0;
    for (;;) {
      const { value, done } = await reader.read();
      if (done) break;
      if (offset + value.length > expected) {
        await reader.cancel();
        return { reason: 'limits' };
      }
      data.set(value, offset);
      offset += value.length;
    }
    return offset === expected
      ? { bytes: data.buffer }
      : { reason: 'incomplete' };
  } finally {
    reader.releaseLock();
  }
}
