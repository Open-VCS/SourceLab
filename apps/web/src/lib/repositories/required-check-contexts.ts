// Match the API's lowercase revision status names and per-scope limit.
export function readCheckContexts(text: string): string[] {
  return text.split(/\r?\n/).map((line) => line.trim()).filter(Boolean).sort();
}

export function validCheckContexts(names: string[]): boolean {
  return names.length <= 20 && new Set(names).size === names.length &&
    names.every((name) => /^[a-z0-9][a-z0-9._/-]{0,79}$/.test(name) && !name.includes('//') && !name.endsWith('/'));
}
