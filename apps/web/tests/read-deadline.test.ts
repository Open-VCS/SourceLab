import { afterEach, describe, expect, it, vi } from 'vitest';
import { ReadTimeoutError, readJsonWithDeadline, readWithDeadline } from '../src/lib/api/read-deadline';

afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

const stalledFetch = () =>
  vi.fn((_path: string, init: RequestInit) => new Promise<Response>((_, reject) => {
    init.signal?.addEventListener('abort', () => reject(new DOMException('Aborted', 'AbortError')));
  }));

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

describe('deadline-bound JSON read', () => {
  it('reads uncached and forwards request options', async () => {
    const fetchMock = vi.fn(async (_path: string, init: RequestInit) => {
      expect(init.cache).toBe('no-store');
      expect(init.method).toBe('POST');
      expect(init.body).toBe('{"a":1}');
      return new Response('{"ok":true}', { status: 200, headers: { 'Content-Type': 'application/json' } });
    });
    vi.stubGlobal('fetch', fetchMock);

    await expect(readJsonWithDeadline('/api/v1/x', { method: 'POST', body: '{"a":1}' }, 'Lookup timed out'))
      .resolves.toEqual({ ok: true });
    expect(fetchMock).toHaveBeenCalledOnce();
  });

  it('aborts the request when the caller cancels', async () => {
    const cancel = new AbortController();
    vi.stubGlobal('fetch', stalledFetch());

    const pending = readJsonWithDeadline('/api/v1/x', { signal: cancel.signal }, 'Lookup timed out');
    cancel.abort();
    await expect(pending).rejects.toMatchObject({ name: 'AbortError' });
  });

  it('honours an explicit cache override', async () => {
    const fetchMock = vi.fn(async (_path: string, init: RequestInit) => {
      expect(init.cache).toBe('no-cache');
      return new Response('{"ok":true}', { status: 200 });
    });
    vi.stubGlobal('fetch', fetchMock);

    await expect(readJsonWithDeadline('/api/v1/x', { cache: 'no-cache' }, 'Lookup timed out'))
      .resolves.toEqual({ ok: true });
  });

  it('resolves a 204 read to undefined', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => new Response(null, { status: 204 })));

    await expect(readJsonWithDeadline('/api/v1/x', {}, 'Lookup timed out')).resolves.toBeUndefined();
  });

  it('still enforces the deadline without a caller signal', async () => {
    vi.useFakeTimers();
    vi.stubGlobal('fetch', stalledFetch());

    const pending = readJsonWithDeadline('/api/v1/x', {}, 'Lookup timed out', 25);
    const rejection = expect(pending).rejects.toBeInstanceOf(ReadTimeoutError);
    await vi.advanceTimersByTimeAsync(25);
    await rejection;
  });
});
