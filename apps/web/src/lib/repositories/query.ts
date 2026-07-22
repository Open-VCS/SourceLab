import type { FilterOptions, Repository, SortOptions } from './model';

// ---------------------------------------------------------------------------
// Pure deterministic query functions over repository data.
// Every function returns a new array — the source is never mutated.
// ---------------------------------------------------------------------------

/** Case-insensitive match helper. */
const matches = (haystack: string, needle: string): boolean =>
  haystack.toLowerCase().includes(needle.toLowerCase());

/**
 * Search repositories by a free-text query.
 *
 * Matches case-insensitively across `owner`, `name`, `description`, and `topics`.
 * Returns a new array; the source is never mutated.
 */
export const searchRepositories = (
  repos: readonly Repository[],
  query: string,
): Repository[] => {
  if (query === '') return [...repos];

  const term = query.toLowerCase();

  return repos.filter((r) =>
    matches(r.owner, term) ||
    matches(r.name, term) ||
    matches(r.description, term) ||
    r.topics.some((t) => matches(t, term)),
  );
};

/**
 * Filter repositories by optional visibility and/or language.
 *
 * When a filter field is omitted, it is not applied.
 * Returns a new array; the source is never mutated.
 */
export const filterRepositories = (
  repos: readonly Repository[],
  options: FilterOptions,
): Repository[] => {
  let result = [...repos];

  if (options.visibility !== undefined) {
    result = result.filter((r) => r.visibility === options.visibility);
  }

  if (options.language !== undefined) {
    result = result.filter((r) => r.language === options.language);
  }

  return result;
};

/**
 * Sort repositories deterministically.
 *
 * - `name`: alphabetical via `localeCompare`.
 * - `updated`: chronological via ISO-8601 string comparison.
 *
 * Default order is `asc` for `name`, `desc` for `updated` (newest first).
 * Returns a new array; the source is never mutated.
 */
export const sortRepositories = (
  repos: readonly Repository[],
  options?: Partial<SortOptions>,
): Repository[] => {
  const field = options?.field ?? 'name';
  const order =
    options?.order ?? (field === 'updated' ? 'desc' : 'asc');

  const sorted = [...repos].sort((a, b) => {
    if (field === 'name') {
      return order === 'asc'
        ? a.name.localeCompare(b.name)
        : b.name.localeCompare(a.name);
    }

    // field === 'updated'
    return order === 'asc'
      ? a.updatedAt.localeCompare(b.updatedAt)
      : b.updatedAt.localeCompare(a.updatedAt);
  });

  return sorted;
};
