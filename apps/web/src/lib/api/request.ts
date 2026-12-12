import { z } from 'zod';

const apiErrorSchema = z.object({
  error: z.string().min(1),
});

interface RequestOptions extends RequestInit {
  allowNonOk?: boolean;
  rawResponse?: boolean;
  /** Prefix for the status fallback when the error envelope is unusable. */
  errorLabel?: string;
}

const fetchAPI = async (path: string, init: RequestInit): Promise<Response> => {
  const response = await fetch(path, {
    credentials: 'same-origin',
    ...init,
    headers: {
      'Content-Type': 'application/json',
      ...init.headers,
    },
  });

  if (response.status === 403 && response.headers.get('X-VersionLab-Web-Policy') === 'required' && typeof window !== 'undefined') {
    window.dispatchEvent(new Event('versionlab:web-policy-required'));
  }
  return response;
};

/** Optional reads treat a concealed or missing resource as absent, not an error. */
export async function requestOptionalJson(path: string, errorMessage: string, signal?: AbortSignal) {
  const response = await fetchAPI(path, { cache: 'no-store', signal });
  if (response.status === 404) return undefined;
  if (!response.ok) throw new Error(errorMessage);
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
    ...init
  } = options;
  const response = await fetchAPI(path, init);
  if (rawResponse) return response;

  if (!response.ok && !allowNonOk) {
    const body = await response.json().catch(() => null);
    const parsed = apiErrorSchema.safeParse(body);
    throw new Error(
      parsed.success
        ? parsed.data.error
        : `${errorLabel} returned ${response.status}`,
    );
  }

  if (response.status === 204) return undefined;
  return response.json();
};
