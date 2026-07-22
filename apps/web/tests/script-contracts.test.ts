import { describe, expect, it } from 'vitest';
import { countPureLoc, sourceSizeReport } from '../scripts/check-source-size.mjs';
import { parseLighthouseScores } from '../scripts/lighthouse-median.mjs';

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
    expect(() => parseLighthouseScores('not json')).toThrow();
  });
});
