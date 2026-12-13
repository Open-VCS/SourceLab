import { z } from 'zod';

/**
 * Server error envelope: `{ error: string, code?: string }`.
 *
 * An unusable optional `code` must never hide a valid `error` message.
 */
export const apiErrorSchema = z.object({
  code: z.string().optional().catch(undefined),
  error: z.string().min(1),
});

export type ApiError = z.infer<typeof apiErrorSchema>;

/** Builds the typed error thrown for an unsuccessful response. */
export type RequestErrorFactory = (
  message: string,
  code: string | undefined,
  status: number,
) => Error;

/** Opt-in error for callers that need to act on an HTTP status, not its wording. */
export class RequestStatusError extends Error {
  constructor(message: string, readonly status: number) {
    super(message);
  }
}

/** A denied authenticated request must not leave protected data on screen. */
export function isRequestAccessDenied(cause: unknown): boolean {
  return cause instanceof RequestStatusError && (cause.status === 401 || cause.status === 403);
}

export const requestErrorWithStatus: RequestErrorFactory = (message, _code, status) =>
  new RequestStatusError(message, status);

export interface RawRequestOptions extends RequestInit {
  /**
   * Default the request to `Content-Type: application/json` unless the caller
   * already supplied a content type (default `true`).
   */
  jsonContentType?: boolean;
}

export interface RequestOptions extends RawRequestOptions {
  allowNonOk?: boolean;
  rawResponse?: boolean;
  /** Prefix for the status fallback when the error envelope is unusable. */
  errorLabel?: string;
  /** Status fallback used when the error envelope is unusable. */
  fallbackMessage?: string | ((status: number) => string);
  /** Builds a domain-specific error instead of a plain `Error`. */
  createError?: RequestErrorFactory;
}

/**
 * Normalize `HeadersInit` (a `Headers` instance, tuple array, or plain record)
 * into a plain record so existing callers keep receiving an object.
 */
const normalizeHeaders = (input?: HeadersInit): Record<string, string> => {
  if (!input) return {};
  if (input instanceof Headers) {
    const record: Record<string, string> = {};
    input.forEach((value, key) => {
      record[key] = value;
    });
    return record;
  }
  if (Array.isArray(input)) return Object.fromEntries(input);
  return { ...input };
};

const hasHeader = (headers: Record<string, string>, name: string): boolean =>
  Object.keys(headers).some((key) => key.toLowerCase() === name.toLowerCase());

const fetchAPI = async (
  path: string,
  init: RequestInit,
  jsonContentType = true,
): Promise<Response> => {
  // FormData bodies must keep the browser-generated multipart boundary.
  const isFormData =
    typeof FormData !== 'undefined' && init.body instanceof FormData;
  const headers = normalizeHeaders(init.headers);
  if (jsonContentType && !isFormData && !hasHeader(headers, 'content-type')) {
    headers['Content-Type'] = 'application/json';
  }
  const response = await fetch(path, {
    credentials: 'same-origin',
    ...init,
    headers,
  });

  if (response.status === 403 && response.headers.get('X-SourceLab-Web-Policy') === 'required' && typeof window !== 'undefined') {
    window.dispatchEvent(new Event('sourcelab:web-policy-required'));
  }
  return response;
};

const failureMessage = (
  status: number,
  errorLabel: string,
  fallbackMessage?: string | ((status: number) => string),
): string => {
  if (typeof fallbackMessage === 'function') return fallbackMessage(status);
  return fallbackMessage ?? `${errorLabel} returned ${status}`;
};

interface Failure {
  message: string;
  code: string | undefined;
}

/** Normalize the server error envelope, falling back when it is unusable. */
const readFailure = async (response: Response, fallback: string): Promise<Failure> => {
  const body = await response.json().catch(() => null);
  const parsed = apiErrorSchema.safeParse(body);
  return parsed.success
    ? { message: parsed.data.error, code: parsed.data.code }
    : { message: fallback, code: undefined };
};

/**
 * Performs a request through the shared transport and returns the raw
 * `Response`. Intended for binary endpoints that must not inherit the JSON
 * content type.
 */
export const requestResponse = async (
  path: string,
  options: RawRequestOptions = {},
): Promise<Response> => {
  const { jsonContentType = true, ...init } = options;
  return fetchAPI(path, init, jsonContentType);
};

/** Optional reads treat a concealed or missing resource as absent, not an error. */
export async function requestOptionalJson(path: string, errorMessage: string, signal?: AbortSignal) {
  const response = await fetchAPI(path, { cache: 'no-store', signal });
  if (response.status === 404 || response.status === 204) return undefined;
  if (!response.ok) {
    const { message } = await readFailure(response, errorMessage);
    throw new Error(message);
  }
  const payload: unknown = await response.json();
  return payload;
}

export const requestJson = async (
  path: string,
  options: RequestOptions = {},
): Promise<unknown> => {
  const {
    allowNonOk = false,
    rawResponse = false,
    errorLabel = 'Repository API',
    fallbackMessage,
    createError,
    jsonContentType = true,
    ...init
  } = options;
  const response = await fetchAPI(path, init, jsonContentType);
  if (rawResponse) return response;

  if (!response.ok && !allowNonOk) {
    const { message, code } = await readFailure(
      response,
      failureMessage(response.status, errorLabel, fallbackMessage),
    );
    throw createError
      ? createError(message, code, response.status)
      : new Error(message);
  }

  if (response.status === 204) return undefined;
  return response.json();
};
