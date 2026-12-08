import { afterEach, describe, expect, it, vi } from 'vitest';
import { ReadTimeoutError, readWithDeadline } from '../src/lib/api/read-deadline';

afterEach(() => { vi.useRealTimers(); });

describe('critical read deadline', () => {
  it('aborts a stalled response rather than leaving callers loading indefinitely', async () => {
    vi.useFakeTimers();
    let observed: AbortSignal | undefined;
    const pending = readWithDeadline((signal) => {
      observed = signal;
      return new Promise<string>(() => {});
    }, 'Lookup timed out', 25);
    const rejection = expect(pending).rejects.toBeInstanceOf(ReadTimeoutError);
    await vi.advanceTimersByTimeAsync(25);
    await rejection;
    expect(observed?.aborted).toBe(true);
  });

  it('returns immediately and does not leave a timer for healthy requests', async () => {
    vi.useFakeTimers();
    await expect(readWithDeadline(async () => 'repository', 'Lookup timed out')).resolves.toBe('repository');
    expect(vi.getTimerCount()).toBe(0);
  });
});
