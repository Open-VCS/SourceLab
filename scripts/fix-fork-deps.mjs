#!/usr/bin/env node
import { readFileSync, writeFileSync, existsSync } from 'fs';
import { join } from 'path';

const root = new URL('../ThirdParty/lore-rust-library', import.meta.url).pathname;

// Read workspace Cargo.toml as raw text for precise member extraction
const wsText = readFileSync(join(root, 'Cargo.toml'), 'utf-8');

// Extract workspace version
const verMatch = wsText.match(/\[workspace\.package\][\s\S]*?^version\s*=\s*"([^"]+)"/m);
const ver = verMatch ? verMatch[1] : null;

// Parse workspace deps as { name: full_value_string }
function parseDeps(text) {
  const deps = {};
  const inDeps = text.match(/\[workspace\.dependencies\]([\s\S]*?)(?=\n\[|$)/);
  if (!inDeps) return deps;
  const lines = inDeps[1].split('\n');
  let curName = null, curVal = '', depth = 0;
  for (const raw of lines) {
    const t = raw.trim();
    if (depth > 0) {
      curVal += '\n' + raw;
      for (const c of raw) { if (c === '{') depth++; if (c === '}') depth--; }
      if (depth === 0) { deps[curName] = curVal.trim(); curName = null; curVal = ''; }
      continue;
    }
    if (!t || t.startsWith('#')) continue;
    const m = t.match(/^([\w-]+)\s*=\s*(.+)/);
    if (m) {
      if (curName) deps[curName] = curVal.trim();
      curName = m[1]; curVal = m[2];
      for (const c of curVal) { if (c === '{') depth++; if (c === '}') depth--; }
      if (depth === 0) { deps[curName] = curVal.trim(); curName = null; curVal = ''; }
    }
  }
  if (curName) deps[curName] = curVal.trim();
  return deps;
}

// Extract members list from workspace Cargo.toml using a simple approach
function parseMembers(text) {
  const mm = text.match(/^members\s*=\s*\[([\s\S]*?)\]/m);
  if (!mm) return [];
  return mm[1].split(',').map(s => s.trim().replace(/"/g, '')).filter(Boolean);
}

const deps = parseDeps(wsText);
const members = parseMembers(wsText);
console.log(`Version: ${ver}, Deps: ${Object.keys(deps).length}, Members: ${members.length}`);

let fixed = 0;
for (const m of members) {
  const cp = join(root, m, 'Cargo.toml');
  if (!existsSync(cp)) { console.warn('MISSING:', m); continue; }
  let c = readFileSync(cp, 'utf-8'), orig = c;

  // Fix version.workspace
  if (ver) c = c.replace(/^version\s*=\s*\{\s*workspace\s*=\s*true\s*\}/m, `version = "${ver}"`);

  // Find { workspace = true } blocks via balanced brace matching
  const refs = [];
  for (let i = 0; i < c.length; ) {
    const braceStart = c.indexOf('{', i);
    if (braceStart === -1) break;
    // Find the key before this brace
    const lineStart = c.lastIndexOf('\n', braceStart) + 1;
    const kv = c.slice(lineStart, braceStart).trim().match(/^([\w-]+)\s*=\s*$/);
    if (!kv) { i = braceStart + 1; continue; }
    let depth = 1, end = braceStart + 1;
    while (depth > 0 && end < c.length) {
      if (c[end] === '{') depth++;
      if (c[end] === '}') depth--;
      end++;
    }
    const block = c.slice(braceStart, end);
    if (/\bworkspace\s*=\s*true\b/.test(block)) {
      refs.push({ key: kv[1], start: lineStart, end, block });
    }
    i = end;
  }

  // Apply fixes from last to first
  for (const r of refs.reverse()) {
    const spec = deps[r.key];
    if (!spec) { console.warn('UNRESOLVED:', m, r.key); continue; }
    const flat = spec.replace(/\s+/g, ' ').trim();
    const pm = flat.match(/path\s*=\s*"([^"]+)"/);
    const repl = pm ? `${r.key} = { path = "../${pm[1]}" }` : `${r.key} = ${flat}`;
    c = c.slice(0, r.start) + repl + '\n' + c.slice(r.end);
  }

  if (c !== orig) { writeFileSync(cp, c); console.log('FIXED:', m); fixed++; }
  else console.log('OK:', m);
}
console.log(`\nFixed ${fixed} crate(s).`);
