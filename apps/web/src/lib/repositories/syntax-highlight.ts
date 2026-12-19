import type { ElementContent } from 'hast';
import bash from 'highlight.js/lib/languages/bash';
import cmake from 'highlight.js/lib/languages/cmake';
import cpp from 'highlight.js/lib/languages/cpp';
import csharp from 'highlight.js/lib/languages/csharp';
import css from 'highlight.js/lib/languages/css';
import dockerfile from 'highlight.js/lib/languages/dockerfile';
import glsl from 'highlight.js/lib/languages/glsl';
import go from 'highlight.js/lib/languages/go';
import ini from 'highlight.js/lib/languages/ini';
import java from 'highlight.js/lib/languages/java';
import javascript from 'highlight.js/lib/languages/javascript';
import json from 'highlight.js/lib/languages/json';
import lua from 'highlight.js/lib/languages/lua';
import python from 'highlight.js/lib/languages/python';
import ruby from 'highlight.js/lib/languages/ruby';
import rust from 'highlight.js/lib/languages/rust';
import sql from 'highlight.js/lib/languages/sql';
import typescript from 'highlight.js/lib/languages/typescript';
import xml from 'highlight.js/lib/languages/xml';
import yaml from 'highlight.js/lib/languages/yaml';
import { createLowlight } from 'lowlight';
import type { PatchLine } from './review-patch';
import { type SyntaxToken, syntaxLanguage, syntaxLanguageForPath } from './syntax-language';

const lowlight = createLowlight({ bash, cmake, cpp, csharp, css, dockerfile, glsl, go, ini, java,
  javascript, json, lua, python, ruby, rust, sql, typescript, xml, yaml });
const maxHighlightSize = 96 * 1024;
const maxLineSize = 4096;
const maxDiffSegments = 128;

/** Only the library can introduce spans; user text always remains a text node. */
function highlightTree(source: string, language: string): ElementContent[] | undefined {
  if (source.length > maxHighlightSize || source.split('\n').some((line) => line.length > maxLineSize)) return;
  try {
    return lowlight.highlight(language, source).children.filter((node): node is ElementContent => node.type !== 'doctype');
  } catch {
    // A failed grammar must never break reading the underlying source.
    return;
  }
}

export function highlightFence(source: string, tag: string): ElementContent[] | undefined {
  const language = syntaxLanguage(tag);
  return language ? highlightTree(source, language) : undefined;
}

/** Flat text tokens for selectable, multi-line source. Never change the displayed text. */
export function highlightSource(source: string, language: string): SyntaxToken[] | undefined {
  const children = highlightTree(source, language);
  if (!children) return;
  const tokens: SyntaxToken[] = [];
  const visit = (nodes: ElementContent[], classes: string) => {
    for (const node of nodes) {
      if (node.type === 'element') {
        const values = node.properties.className;
        const nested = Array.isArray(values) ? values.join(' ') : '';
        visit(node.children, `${classes} ${nested}`.trim());
      } else if (node.type === 'text' && node.value) {
        tokens.push({ text: node.value, classes });
      }
    }
  };
  visit(children, '');
  return tokens.map(token => token.text).join('') === source ? tokens : undefined;
}

export function highlightLines(lines: readonly string[], language: string): SyntaxToken[][] | undefined {
  if (lines.length > maxHighlightSize) return;
  let length = lines.length;
  for (const line of lines) {
    length += line.length;
    if (length > maxHighlightSize) return;
  }
  const tokens = highlightSource(lines.join('\n'), language);
  if (!tokens || !lines.length) return;
  const rows: SyntaxToken[][] = [[]];
  for (const token of tokens) {
    token.text.split('\n').forEach((text, index) => {
      if (index > 0) rows.push([]);
      if (text) rows.at(-1)?.push({ text, classes: token.classes });
    });
  }
  return rows.length === lines.length ? rows : undefined;
}

export type DiffSyntax = Record<'head' | 'base', Map<PatchLine, readonly SyntaxToken[]>>;

export function highlightDiff(files: readonly { path: string; lines: readonly PatchLine[] }[]): DiffSyntax {
  const result: DiffSyntax = { head: new Map(), base: new Map() };
  let budget = maxHighlightSize;
  let segments = maxDiffSegments;
  for (const file of files) {
    const language = syntaxLanguageForPath(file.path);
    if (!language) continue;
    for (const side of ['head', 'base'] as const) {
      let hunk: PatchLine[] = [];
      const flush = () => {
        if (!hunk.length || budget <= 0 || segments <= 0) return;
        segments--;
        budget -= hunk.reduce((size, line) => size + line.text.length + 1, 0);
        if (budget < 0) return;
        const tokens = highlightLines(hunk.map((line) => line.text), language);
        tokens?.forEach((row, index) => {
          const line = hunk[index];
          if (line) result[side].set(line, row);
        });
      };
      for (const line of file.lines) {
        if (line.kind === 'hunk' || line.kind === 'meta') {
          flush();
          hunk = [];
        } else if (line.kind !== (side === 'head' ? 'delete' : 'add')) hunk.push(line);
      }
      flush();
      if (budget <= 0 || segments <= 0) return result;
    }
  }
  return result;
}
