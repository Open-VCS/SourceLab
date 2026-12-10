const reserved = new Set(['admin', 'dashboard', 'device', 'explore', 'register', 'repositories', 'search', 'sign-in']);

// Preserve legacy links for existing namespaces that overlap fixed app routes.
export function organisationHref(slug: string, id: string): string {
  if (!/^[a-z0-9]+(?:-[a-z0-9]+)*$/i.test(slug) || reserved.has(slug.toLowerCase())) {
    return `/dashboard/directory?${new URLSearchParams({ view: 'organisation', id })}`;
  }
  return `/${encodeURIComponent(slug)}`;
}
