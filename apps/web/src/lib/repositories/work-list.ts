// A new search or filter starts on page one without dropping the active view.
export function workListHref(url: Pick<URL, 'pathname' | 'search'>, changes: Record<string, string | null>): string {
  const params = new URLSearchParams(url.search);
  params.delete('page');
  for (const [key, value] of Object.entries(changes)) {
    if (value) params.set(key, value);
    else params.delete(key);
  }
  return url.pathname + (params.size ? `?${params}` : '');
}
