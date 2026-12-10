import { describe, expect, it } from 'vitest';
import { compareUnrealNodeConflicts } from '../src/lib/repositories/unreal-node-conflicts';
import type { UnrealGraphs } from '../src/lib/repositories/unreal-graphs';

const id = 'd62402be461620ba29ce2db4201056e8';
const pinId = '15689040a1ff5591a2012292d0c44e11';
function snapshot(x: number | null, y = 0, value: string | null = null, nodeId = id): UnrealGraphs {
  return { complete: false, entries: [{ id: 'EventGraph', name: 'EventGraph', kind: 'Blueprint', edges: [], nodes: [{
    id: nodeId, title: 'Event BeginPlay', kind: 'K2Node_Event', x, y,
    pins: [{ id: pinId, name: 'Input', direction: 'input', type: 'number', defaultValue: value }],
  }] }] };
}

describe('three-way Unreal node overlap', () => {
  it('marks different edits to the same decoded field of a stable node', () => {
    const conflicts = compareUnrealNodeConflicts(snapshot(20), snapshot(80), snapshot(60)).get('EventGraph');
    expect(conflicts?.get(id)).toEqual([{ label: 'Horizontal position', ancestor: 20, target: 80, source: 60 }]);
  });
  it('does not confuse independent fields, matching changes, or unavailable coordinates with conflicts', () => {
    expect(compareUnrealNodeConflicts(snapshot(20), snapshot(80), snapshot(20, 64)).size).toBe(0);
    expect(compareUnrealNodeConflicts(snapshot(20), snapshot(80), snapshot(80)).size).toBe(0);
    expect(compareUnrealNodeConflicts(snapshot(null), snapshot(80), snapshot(60)).size).toBe(0);
  });
  it('uses stable pin identity and never promotes fallback object names as real node overlaps', () => {
    const conflicts = compareUnrealNodeConflicts(snapshot(20), snapshot(20, 0, '11'), snapshot(20, 0, '12')).get('EventGraph');
    expect(conflicts?.get(id)).toEqual([{ label: 'Input: default value', ancestor: null, target: '11', source: '12' }]);
    const fallback = 'export:EventGraph.EventNode';
    expect(compareUnrealNodeConflicts(snapshot(20, 0, null, fallback), snapshot(80, 0, null, fallback), snapshot(60, 0, null, fallback)).size).toBe(0);
  });
});
