import { pathToFileURL } from 'node:url';

/**
 * Detect whether a module was invoked as a CLI entry point without assuming the
 * on-disk path is URL-safe (spaces, `#`, `?`, unicode, Windows drive letters).
 * @param {string} moduleUrl the importing module's `import.meta.url`
 * @param {string | undefined} argv1 `process.argv[1]`
 */
export function isCliEntry(moduleUrl, argv1) {
  if (typeof argv1 !== 'string' || argv1.length === 0) return false;
  return moduleUrl === pathToFileURL(argv1).href;
}
