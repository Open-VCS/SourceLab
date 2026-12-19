import { describe, expect, it } from 'vitest';
import { renderMarkdown } from '../src/lib/markdown';
import { type PatchLine, splitReviewRows } from '../src/lib/repositories/review-patch';
import { highlightDiff, highlightFence, highlightLines, highlightSource } from '../src/lib/repositories/syntax-highlight';
import { syntaxLanguage, syntaxLanguageForPath } from '../src/lib/repositories/syntax-language';

describe('SourceLab syntax highlighting', () => {
  it('selects known source, config and shader grammars without guessing unknown files', () => {
    expect([
      'Source/model.HPP', 'shaders/scene.usf', 'Game.uproject', '.sourcelab-ci.yml',
      'infra/Dockerfile.dev', 'CMakeLists.txt', 'report.txt', 'unknown', 'notes.constructor',
    ].map(syntaxLanguageForPath)).toEqual(['cpp', 'cpp', 'json', 'yaml', 'dockerfile', 'cmake', undefined, undefined, undefined]);
    expect(syntaxLanguage('C++')).toBe('cpp');
    expect(syntaxLanguage('toString')).toBeUndefined();
  });

  it('keeps exact source lines and recognizes multiline comments, strings and names', () => {
    const lines = ['/* start', 'const in comment */', 'const constraint = "<script>";', '', 'export { constraint };'];
    const result = highlightLines(lines, 'javascript');
    expect(result?.map((row) => row.map((token) => token.text).join(''))).toEqual(lines);
    expect(result?.[1]).toEqual([{ text: lines[1], classes: 'hljs-comment' }]);
    expect(result?.[2]?.find((part) => part.text === 'const')?.classes).toBe('hljs-keyword');
    expect(result?.[2]?.find((part) => part.text.includes('<script>'))?.classes).toBe('hljs-string');
    expect(result?.[2]?.find((part) => part.classes === 'hljs-keyword' && part.text === 'constraint')).toBeUndefined();
  });

  it('uses a plain-text fallback beyond its limits', () => {
    expect(highlightLines(['a'.repeat(4097)], 'javascript')).toBeUndefined();
    expect(highlightLines(Array.from({ length: 1000 }, () => 'x'.repeat(100)), 'javascript')).toBeUndefined();
  });

  it('keeps exact whole-file and hunk text including markup, tabs, blank lines, CRLF and a missing final newline', () => {
    const text = 'package demo\r\n\r\n\tconst message = "<img>"';
    const tokens = highlightSource(text, 'go');
    expect(tokens?.map(token => token.text).join('')).toBe(text);
    expect(tokens?.filter(token => token.classes === 'hljs-keyword').map(token => token.text)).toEqual(['package', 'const']);
    expect(tokens?.find(token => token.classes === 'hljs-string')?.text).toBe('"<img>"');
    expect(highlightSource('x'.repeat(4097), 'go')).toBeUndefined();
    expect(highlightSource('a\n'.repeat(50_000), 'go')).toBeUndefined();
  });

  it('keeps old and new diff context independent while preserving row identity', () => {
    const rows = [
      { kind: 'hunk', text: '@@ -1,3 +1,3 @@' },
      { kind: 'delete', text: '/*', base: 1 },
      { kind: 'add', text: 'const x = 1;', head: 1 },
      { kind: 'context', text: 'const y = 2;', base: 2, head: 2 },
      { kind: 'delete', text: '*/', base: 3 },
      { kind: 'add', text: 'return y;', head: 3 },
    ] as const satisfies readonly PatchLine[];
    const tokens = highlightDiff([{ path: 'a.ts', lines: rows }]);
    expect(tokens.head.get(rows[0])).toBeUndefined();
    expect(tokens.base.get(rows[1])?.[0]?.classes).toBe('hljs-comment');
    expect(tokens.head.get(rows[2])?.[0]?.classes).toBe('hljs-keyword');
    expect(tokens.head.get(rows[3])?.[0]?.classes).toBe('hljs-keyword');
    expect(tokens.base.get(rows[3])?.[0]?.classes).toBe('hljs-comment');
    expect(splitReviewRows(rows)[1]).toMatchObject({ base: rows[1], head: rows[2] });
  });

  it('escapes author HTML in recognized and unknown Markdown fences', () => {
    const source = ['```js', 'const content = "<img src=x>";', '```', '', '~~~unknown', '<script>bad</script>', '~~~'].join('\n');
    const html = renderMarkdown(source, 'test', undefined, highlightFence);
    expect(html).toContain('class="hljs-keyword">const');
    expect(html).not.toContain('<img ');
    expect(html).not.toContain('<script>');
    expect(html).toContain('language-unknown');
    expect(html).toContain('&#x3C;script>bad');
  });
});
