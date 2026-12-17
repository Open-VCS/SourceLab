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

export function workListPage(value: string | null): number {
  if (!value || !/^\d+$/.test(value)) return 1;
  const page = Number(value);
  return Number.isSafeInteger(page) && page > 0 ? page : 1;
}

export function workListPageHref(url: Pick<URL, 'pathname' | 'search'>, number: number): string {
  return workListHref(url, { page: number > 1 ? String(number) : null });
}

export function correctedWorkListPage(url: Pick<URL, 'pathname' | 'search'>, totalPages: number): string | null {
  const value = new URLSearchParams(url.search).get('page');
  if (value === null) return null;
  const number = Math.min(workListPage(value), Math.max(1, totalPages));
  return number <= 1 || value !== String(number) ? workListPageHref(url, number) : null;
}
