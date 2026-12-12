/** Builds a same-origin API path for a repository subresource. */
export const repositoryEndpoint = (repoId: string, subpath = ''): string =>
  `/api/v1/repos/${encodeURIComponent(repoId)}${subpath ? `/${subpath}` : ''}`;

/** Appends the serialized query only when it has entries. */
export const withQuery = (path: string, params: URLSearchParams): string => {
  const query = params.toString();
  return query ? `${path}?${query}` : path;
};
