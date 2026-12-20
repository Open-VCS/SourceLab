import type { ConflictPreview, MergeSegment } from '$lib/api/pull-conflicts';

type File = ConflictPreview['files'][number];
type Conflict = Extract<MergeSegment, { kind: 'conflict' }>;
export type Side = 'source' | 'target';
export type Draft = {
  segments: MergeSegment[];
  manualOnly: boolean;
  token: string;
  choices: (Side | undefined)[];
  manual: string | null;
  reviewing: boolean;
  dirty: boolean;
  current: number;
};

export function startDraft(file: File): Draft {
  // Old servers cannot identify conflicting lines. Never label a two-way
  // comparison as a hunk or silently pick a side as if it had been merged.
  const segments: MergeSegment[] = file.segments ?? [{ kind: 'conflict', source: file.source, target: file.target }];
  const corpus = [file.source, file.target, ...segments.flatMap(s => s.kind === 'clean' ? [s.text] : [s.source, s.target])].join('\0');
  let token = '· conflict ';
  for (let salt = 1; corpus.includes(token); salt++) token = `· conflict (${salt}) `;
  return { segments, manualOnly: !file.segments, token, choices: [],
    manual: null, reviewing: false, dirty: false, current: 0 };
}

export function conflicts(draft: Draft): Conflict[] {
  return draft.segments.filter((s): s is Conflict => s.kind === 'conflict');
}

function marked(draft: Draft, segment: Conflict, i: number) {
  const label = `${draft.token}${i + 1}`;
  const terminated = (s: string) => !s || s.endsWith('\n') ? s : s + '\n';
  return `<<<<<<< Source ${label}\n${terminated(segment.source)}======= ${label}\n${terminated(segment.target)}>>>>>>> Target ${label}\n`;
}

function piece(draft: Draft, segment: MergeSegment, i: number) {
  if (segment.kind === 'clean') return segment.text;
  const side = draft.choices[i];
  return side ? segment[side] : marked(draft, segment, i);
}

export function assembled(draft: Draft) {
  if (draft.manual !== null) return draft.manual;
  let i = 0;
  return draft.segments.map(s => piece(draft, s, s.kind === 'conflict' ? i++ : -1)).join('');
}

export function hunkLine(draft: Draft, n: number) {
  let i = 0, line = 0;
  for (const segment of draft.segments) {
    if (segment.kind === 'conflict' && i === n) break;
    const text = piece(draft, segment, segment.kind === 'conflict' ? i++ : -1);
    for (const char of text) if (char === '\n') line++;
  }
  return line;
}

export function unresolved(draft: Draft) {
  const count = conflicts(draft).length;
  if (draft.manual !== null) {
    // Look only for our per-preview markers, not legitimate source lines such
    // as Markdown separators or examples of Git conflict markers.
    const remaining = new Set<string>();
    for (const line of draft.manual.split('\n')) {
      const at = line.indexOf(draft.token);
      if (at !== -1) remaining.add(line.slice(at).trimEnd());
    }
    return remaining.size;
  }
  return count - draft.choices.filter(Boolean).length;
}

export function choose(draft: Draft, i: number, side: Side): Draft {
  if (draft.manual !== null) return draft; // Never replace custom edits on navigation.
  const choices = [...draft.choices];
  choices[i] = side;
  return { ...draft, choices, dirty: true, reviewing: false };
}
