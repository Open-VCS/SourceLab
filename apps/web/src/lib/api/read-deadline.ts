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
