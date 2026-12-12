import { type RequestOptions, requestJson } from './request';

/** Keep critical reads from leaving an entire page on an indefinite loading state. */
export class ReadTimeoutError extends Error {}

export async function readWithDeadline<T>(
  read: (signal: AbortSignal) => Promise<T>,
  message: string,
  milliseconds = 10_000,
): Promise<T> {
  const controller = new AbortController();
  let timer: ReturnType<typeof setTimeout> | undefined;
  try {
    const deadline = new Promise<never>((_, reject) => {
      timer = setTimeout(() => {
        reject(new ReadTimeoutError(message));
        controller.abort();
      }, milliseconds);
    });
    return await Promise.race([deadline, read(controller.signal)]);
  } finally {
    clearTimeout(timer);
  }
}

/**
 * Options for {@link readJsonWithDeadline}: any request option except
 * `rawResponse`, which only makes sense for a raw response reader.
 */
export type DeadlineReadOptions = Omit<RequestOptions, 'rawResponse'>;

/**
 * Run a critical JSON read under the shared deadline.
 *
 * The request is uncached by default (`cache: 'no-store'`); pass an explicit
 * `cache` to override. The caller's cancellation signal is composed with the
 * deadline so either one aborts the request. By default, non-2xx responses
 * reject with the normalized error, and a `204 No Content` resolves to
 * `undefined`, so callers validate the parsed JSON payload themselves.
 */
export function readJsonWithDeadline(
  path: string,
  options: DeadlineReadOptions,
  message: string,
  milliseconds?: number,
): Promise<unknown> {
  const { signal, cache = 'no-store', ...rest } = options;
  return readWithDeadline(
    (deadline) =>
      requestJson(path, {
        ...rest,
        cache,
        signal: signal ? AbortSignal.any([signal, deadline]) : deadline,
      }),
    message,
    milliseconds,
  );
}
