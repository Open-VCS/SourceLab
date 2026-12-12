const CSRF_COOKIE_NAME = 'versionlab_csrf';
const LEGACY_CSRF_COOKIE_NAME = 'sourcelab_csrf'; // Existing browser sessions after upgrade.

/**
 * Read the CSRF synchronizer token from the non-HttpOnly cookie.
 * Returns `undefined` when the cookie is absent (e.g. not yet authenticated).
 */
export const readCsrfToken = (): string | undefined => {
  if (typeof document === 'undefined') return undefined;
  const cookies = document.cookie.split('; ');
  const match = cookies.find((pair) => pair.startsWith(`${CSRF_COOKIE_NAME}=`))
    ?? cookies.find((pair) => pair.startsWith(`${LEGACY_CSRF_COOKIE_NAME}=`));
  return match?.split('=').slice(1).join('=');
};

/** Headers for an unsafe same-origin request, including the CSRF token. */
export const mutationHeaders = (): Record<string, string> => {
  const token = readCsrfToken();
  return token ? { 'X-CSRF-Token': token } : {};
};
