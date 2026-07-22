import { describe, expect, it } from 'vitest';
import { countPureLoc, sourceSizeReport } from '../scripts/check-source-size.mjs';
import { assertPassingScores, collectAuditScores, parseLighthouseScores } from '../scripts/lighthouse-median.mjs';

describe('source-size parser', () => {
  it('counts authored lines but ignores blanks and comments', () => {
    expect(countPureLoc('const ready = true;\n\n// note\n/* detail */\nready;')).toBe(2);
    expect(countPureLoc(Array.from({ length: 251 }, () => 'value;').join('\n'))).toBe(251);
  });

  it('reports a readable file and fails when a requested file cannot be read', () => {
    expect(sourceSizeReport([])).toEqual([]);
    expect(() => sourceSizeReport(['apps/web/missing.ts'])).toThrow(/Unable to read/);
  });
});

describe('lighthouse parser', () => {
  it('runs one audit per run and derives all four medians from shared results', () => {
    const calls: Array<{ url: string; preset: string }> = [];
    const runner = (url: string, preset: 'mobile' | 'desktop') => {
      calls.push({ url, preset });
      return { performance: calls.length, accessibility: 10, 'best-practices': 20, seo: 30 };
    };

    const result = collectAuditScores('/forge', 'mobile', 3, runner);

    expect(calls).toHaveLength(3);
    expect(calls).toEqual([
      { url: '/forge', preset: 'mobile' },
      { url: '/forge', preset: 'mobile' },
      { url: '/forge', preset: 'mobile' },
    ]);
    expect(result).toEqual({ performance: 2, accessibility: 10, 'best-practices': 20, seo: 30 });
  });

  it('requires exactly four category scores', () => {
    expect(parseLighthouseScores('{"scores":{"performance":1,"accessibility":1,"best-practices":1,"seo":1}}')).toEqual({
      performance: 1,
      accessibility: 1,
      'best-practices': 1,
      seo: 1,
    });
  });

  it('fails closed on missing or malformed scores', () => {
    expect(() => parseLighthouseScores('{"scores":{"performance":1}}')).toThrow();
    expect(() => parseLighthouseScores('{"scores":{"performance":1,"accessibility":1,"best-practices":1,"seo":1,"extra":1}}')).toThrow();
    expect(() => parseLighthouseScores('Performance 100\nPerformance 99\nAccessibility 100\nBest Practices 100\nSEO 100')).toThrow();
    expect(() => parseLighthouseScores('not json')).toThrow();
    expect(() => assertPassingScores({ performance: 99, accessibility: 100, 'best-practices': 100, seo: 100 })).toThrow();
  });
});
