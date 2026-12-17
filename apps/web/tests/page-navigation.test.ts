import { describe, expect, test } from 'vitest';
import { visiblePageLinks } from '../src/lib/page-navigation';
import { correctedWorkListPage, workListPage, workListPageHref } from '../src/lib/repositories/work-list';

describe('bounded repository pagination links', () => {
  test('shows all short results and a small window for large counts', () => {
    expect(visiblePageLinks(1, 0)).toEqual([]);
    expect(visiblePageLinks(1, 3)).toEqual([1, 2, 3]);
    expect(visiblePageLinks(1, 2000)).toEqual([1, 2, 3, 4, 5, 'gap', 2000]);
    expect(visiblePageLinks(172, 2000)).toEqual([1, 'gap', 171, 172, 173, 'gap', 2000]);
    expect(visiblePageLinks(1999, 2000)).toEqual([1, 'gap', 1996, 1997, 1998, 1999, 2000]);
  });

  test('retains repository view and filters while correcting stale URLs', () => {
    const url = new URL('https://fixture.example.test/owner/repo?view=pulls&state=closed&q=render&page=19');
    expect(workListPageHref(url, 2)).toBe('/owner/repo?view=pulls&state=closed&q=render&page=2');
    expect(correctedWorkListPage(url, 3)).toBe('/owner/repo?view=pulls&state=closed&q=render&page=3');
    expect(correctedWorkListPage(url, 22)).toBeNull();
    expect(correctedWorkListPage(url, 0)).toBe('/owner/repo?view=pulls&state=closed&q=render');
    for (const raw of [null, '-1', '2e3', 'NaN', '1.2', '9007199254740992']) expect(workListPage(raw)).toBe(1);
  });
});
