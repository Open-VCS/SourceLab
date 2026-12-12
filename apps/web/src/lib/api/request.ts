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

export interface RequestOptions extends RequestInit {
  allowNonOk?: boolean;
  rawResponse?: boolean;
  /** Prefix for the status fallback when the error envelope is unusable. */
  errorLabel?: string;
  /** Status fallback used when the error envelope is unusable. */
  fallbackMessage?: string | ((status: number) => string);
  /** Builds a domain-specific error instead of a plain `Error`. */
  createError?: RequestErrorFactory;
}

const fetchAPI = async (path: string, init: RequestInit): Promise<Response> => {
  // FormData bodies must keep the browser-generated multipart boundary.
  const isFormData =
    typeof FormData !== 'undefined' && init.body instanceof FormData;
  const response = await fetch(path, {
    credentials: 'same-origin',
    ...init,
    headers: {
      ...(isFormData ? {} : { 'Content-Type': 'application/json' }),
      ...init.headers,
    },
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
    ...init
  } = options;
  const response = await fetchAPI(path, init);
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
