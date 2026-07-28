#!/usr/bin/env node

/**
 * Remove stale build artifacts from a target directory.
 *
 * This is NOT cargo clean. Only removes files that have aged past a
 * configurable threshold and does NOT touch anything that would force
 * cargo to recompile.
 */

import { rmSync, existsSync, readdirSync, statSync } from 'node:fs';
import { resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

const __dirname = fileURLToPath(new URL('.', import.meta.url));
const root = resolve(__dirname, '..');

// --- help ---

const HELP = `\
Usage: reclaim [age] [options]

Remove stale build artifacts from a target directory.

This is NOT cargo clean. Only removes files that have aged past a
configurable threshold and does NOT touch cargo's dependency build
output, incremental cache, or build scripts.

Positional:
  age    Duration string like "2h", "30m", "24h", "7d"
         (default: 24h)

Options:
  --prune              Prune older duplicate incremental compilation
                       folders in <target>/{debug,release}/incremental/,
                       keeping only the newest per crate.
  --dry-run            Show what would be removed without deleting anything
  --help, -h           Show this help

Examples:
  reclaim
  reclaim 30m
  reclaim 2h --dry-run
  reclaim 7d --target some/other/target
  reclaim --prune
  reclaim --prune --dry-run
`;

// --- arg parsing ---

let dryRun = false;
let doPrune = false;
let ageRaw;
let targetPath;

const args = process.argv.slice(2);
for (let i = 0; i < args.length; i++) {
  const arg = args[i];
  if (arg === '--help' || arg === '-h') {
    process.stdout.write(HELP);
    process.exit(0);
  } else if (arg === '--dry-run') {
    dryRun = true;
  } else if (arg === '--prune') {
    doPrune = true;
  } else if (arg === '--target') {
    targetPath = args[++i];
    if (!targetPath || targetPath.startsWith('--')) {
      process.stderr.write('[reclaim] error: --target requires a path argument\n');
      process.exit(1);
    }
  } else if (!ageRaw) {
    ageRaw = arg;
  }
}

const targetDir = targetPath ? resolve(targetPath) : resolve(root, 'target');

function parseAge(raw) {
  const m = raw.match(/^(\d+)\s*(m|min|h|hr|d|day)s?$/);
  if (!m) {
    process.stderr.write(`[reclaim] invalid age: "${raw}" (use e.g. 30m, 2h, 7d)\n`);
    process.exit(1);
  }
  const n = Number(m[1]);
  switch (m[2]) {
    case 'm':
    case 'min': return n / 60;
    case 'h':
    case 'hr': return n;
    case 'd':
    case 'day': return n * 24;
    default: return n;
  }
}

const ageHours = parseAge(ageRaw ?? '24h');
const ageMs = ageHours * 60 * 60 * 1000;

function fmtAge() {
  if (ageHours < 1) return `${Math.round(ageHours * 60)}m`;
  if (ageHours % 24 === 0) return `${ageHours / 24}d`;
  return `${ageHours}h`;
}

function log(msg) {
  process.stdout.write(`[reclaim] ${msg}\n`);
}

function isStale(p) {
  try {
    return Date.now() - statSync(p).mtimeMs > ageMs;
  } catch {
    return false;
  }
}

function rmDir(path, desc) {
  if (!existsSync(path)) return;
  if (!isStale(path)) {
    log(`skipping ${desc} (modified within last ${fmtAge()})`);
    return;
  }
  const action = dryRun ? 'would remove' : 'removing';
  log(`${action} ${desc} ...`);
  if (!dryRun) rmSync(path, { recursive: true, force: true });
}

function rmFile(path, desc) {
  if (!existsSync(path)) return;
  if (!isStale(path)) {
    log(`skipping ${desc} (modified within last ${fmtAge()})`);
    return;
  }
  const action = dryRun ? 'would remove' : 'removing';
  log(`${action} ${desc} ...`);
  if (!dryRun) rmSync(path, { force: true });
}
function dirSize(dir) {
  let total = 0;
  try {
    for (const e of readdirSync(dir, { withFileTypes: true })) {
      const p = resolve(dir, e.name);
      if (e.isDirectory()) total += dirSize(p);
      else if (e.isFile()) total += statSync(p).size;
    }
  } catch {}
  return total;
}

function fmtBytes(bytes) {
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KiB`;
  if (bytes < 1024 * 1024 * 1024) return `${(bytes / (1024 * 1024)).toFixed(1)} MiB`;
  return `${(bytes / (1024 * 1024 * 1024)).toFixed(2)} GiB`;
}

function pruneIncremental() {
  const bases = ['', 'llvm-cov-target'];
  const profiles = ['debug', 'release'];
  let totalBytes = 0;

  for (const base of bases) {
    for (const profile of profiles) {
      const profileDir = resolve(targetDir, base, profile);
      if (!existsSync(profileDir)) continue;

      const label = base ? `${base}/${profile}` : profile;

      // Check every immediate subdirectory under the profile root
      for (const sub of readdirSync(profileDir, { withFileTypes: true })) {
        if (!sub.isDirectory()) continue;
        const dir = resolve(profileDir, sub.name);

        // Collect both directories and files matching prefix-hash pattern
        const dirEnts = readdirSync(dir, { withFileTypes: true });

        // --- Deduplicate directories (e.g. build/, incremental/) ---
        const dirs = dirEnts.filter(d => d.isDirectory() && d.name.includes('-'));
        const dirGroups = groupByPrefix(dirs, dir);
        for (const [, items] of dirGroups) {
          if (items.length < 2) continue;
          items.sort((a, b) => b.mtimeMs - a.mtimeMs);
          const keep = items[0];
          for (let i = 1; i < items.length; i++) {
            const itemPath = items[i].path;
            const sz = dryRun ? dirSize(itemPath) : 0;
            const action = dryRun ? 'would remove' : 'removing';
            log(`${action} ${label}/${sub.name}/${items[i].name} (${fmtBytes(sz)}, older duplicate of ${keep.name})`);
            if (!dryRun) {
              totalBytes += dirSize(itemPath);
              rmSync(itemPath, { recursive: true, force: true });
            } else {
              totalBytes += sz;
            }
          }
        }

        // --- Deduplicate files matching prefix-hash.ext (e.g. deps/) ---
        const files = dirEnts
          .filter(f => f.isFile())
          .map(f => {
            const name = f.name;
            // Find the split between hash and extension
            // name looks like: prefix-hash.ext  or  libprefix-hash.ext
            const dashIdx = name.lastIndexOf('-');
            if (dashIdx === -1) return null;
            const dotIdx = name.indexOf('.', dashIdx);
            if (dotIdx === -1) return null;
            const prefix = name.slice(0, dashIdx);
            const ext = name.slice(dotIdx); // includes the dot
            return {
              name,
              path: resolve(dir, name),
              mtimeMs: statSync(resolve(dir, name)).mtimeMs,
              size: statSync(resolve(dir, name)).size,
              groupKey: `${prefix}${ext}`,
            };
          })
          .filter(Boolean);

        const fileGroups = new Map();
        for (const f of files) {
          if (!fileGroups.has(f.groupKey)) fileGroups.set(f.groupKey, []);
          fileGroups.get(f.groupKey).push(f);
        }

        for (const [, items] of fileGroups) {
          if (items.length < 2) continue;
          items.sort((a, b) => b.mtimeMs - a.mtimeMs);
          const keep = items[0];
          for (let i = 1; i < items.length; i++) {
            const sz = items[i].size;
            const action = dryRun ? 'would remove' : 'removing';
            log(`${action} ${label}/${sub.name}/${items[i].name} (${fmtBytes(sz)}, older duplicate of ${keep.name})`);
            if (!dryRun) {
              rmSync(items[i].path, { force: true });
            }
            totalBytes += sz;
          }
        }
      }
    }
  }

  if (totalBytes > 0) {
    log(`${dryRun ? 'would reclaim' : 'reclaimed'} ${fmtBytes(totalBytes)}`);
  }
}

/* Extract prefix-hash dirs/files from a list of directory entries */
function groupByPrefix(entries, parentDir) {
  const groups = new Map();
  for (const e of entries) {
    const dashIdx = e.name.lastIndexOf('-');
    if (dashIdx === -1) continue;
    const prefix = e.name.slice(0, dashIdx);
    if (!groups.has(prefix)) groups.set(prefix, []);
    groups.get(prefix).push({
      name: e.name,
      path: resolve(parentDir, e.name),
      mtimeMs: statSync(resolve(parentDir, e.name)).mtimeMs,
    });
  }
  return groups;
}

// --- main ---

let exitCode = 0;

try {
  log(`target: ${targetDir}`);
  log(`threshold: ${fmtAge()}${dryRun ? ' (dry-run)' : ''}`);

  // Temp directory — accumulates transient files during builds
  rmDir(resolve(targetDir, 'tmp'), 'temp files');

  // Rustc metadata — single tiny file, safe to clear when stale
  rmFile(resolve(targetDir, '.rustc_info.json'), 'rustc metadata');

  // Raw profiling data from coverage runs — each run drops a dozen+ .profraw files
  let profrawCount = 0;
  if (existsSync(targetDir)) {
    for (const entry of readdirSync(targetDir)) {
      if (!entry.endsWith('.profraw')) continue;
      const p = resolve(targetDir, entry);
      if (!isStale(p)) continue;
      const action = dryRun ? 'would remove' : 'removing';
      log(`${action} ${entry} ...`);
      if (!dryRun) rmSync(p, { force: true });
      profrawCount++;
    }
  }
  if (profrawCount > 0) {
    log(`${dryRun ? 'would remove' : 'removed'} ${profrawCount} raw profiling data files`);
  }
  if (doPrune) {
    pruneIncremental();
  }

  log(`done${dryRun ? ' (dry-run — nothing deleted)' : ' — cargo build will NOT recompile anything'}`);
} catch (e) {
  process.stderr.write(`[reclaim] error: ${e.message}\n`);
  exitCode = 1;
}

process.exit(exitCode);
