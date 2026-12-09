import { describe, expect, it } from 'vitest';
import {
  compareUnrealGraphs, graphBounds, graphLayout, type UnrealGraph, type UnrealGraphEdge, type UnrealGraphNode, unrealEdgeKey, unrealGraphsSchema, unrealPinKey,
} from '../src/lib/repositories/unreal-graphs';
import { compareMaterialInstances, unrealMaterialInstanceSchema } from '../src/lib/repositories/unreal-material-instance';

const pair = {
  id: 'EventGraph', name: 'Event Graph', kind: 'EdGraph',
  nodes: [
    { id: 'node1', title: 'Begin Play', kind: 'K2Node_Event', x: -70, y: 130, pins: [{ id: 'then', name: 'then', direction: 'output', type: 'exec', defaultValue: null }] },
    { id: 'node2', title: 'Print String', kind: 'K2Node_CallFunction', x: 320, y: 155, pins: [{ id: 'execute', name: 'execute', direction: 'input', type: 'exec', defaultValue: null }] },
  ],
  edges: [{ sourceNode: 'node1', sourcePin: 'then', targetNode: 'node2', targetPin: 'execute' }],
} satisfies UnrealGraph & { nodes: [UnrealGraphNode, UnrealGraphNode]; edges: [UnrealGraphEdge] };

describe('Unreal graph snapshots', () => {
  it('validates exact serialized endpoints rather than synthesizing broken connections', () => {
    expect(unrealGraphsSchema.safeParse({ complete: true, entries: [pair] }).success).toBe(true);
    const broken = { ...pair, edges: [{ ...pair.edges[0], sourcePin: 'unknown' }] };
    expect(unrealGraphsSchema.safeParse({ complete: true, entries: [broken] }).success).toBe(false);
    expect(unrealGraphsSchema.safeParse({ complete: true, entries: [pair, pair] }).success).toBe(false);
  });
  it('distinguishes a moved node, a changed pin default, and a removed connection', () => {
    const moved = { ...pair, nodes: [{ ...pair.nodes[0], y: 160 }, pair.nodes[1]] };
    expect(compareUnrealGraphs(pair, moved).nodes.get('node1')).toBe('moved');
    const changed: UnrealGraph = { ...pair, nodes: [pair.nodes[0], { ...pair.nodes[1], pins: [
      { id: 'execute', name: 'execute', direction: 'input', type: 'exec', defaultValue: 'new default' },
    ] }] };
    expect(compareUnrealGraphs(pair, changed).nodes.get('node2')).toBe('changed');
    const delta = compareUnrealGraphs(pair, { ...pair, edges: [] });
    expect(delta.edges.get(unrealEdgeKey(pair.edges[0]))).toBe('removed');
    expect(delta.changed).toBe(2);
    expect(compareUnrealGraphs(undefined, pair).added).toBe(2);
    expect(compareUnrealGraphs(pair, undefined).removed).toBe(2);
  });
  it('uses one coordinate system on both sides and attaches wires to actual pin bounds', () => {
    const before = graphLayout(pair);
    const after = graphLayout({ ...pair, nodes: [pair.nodes[0], { ...pair.nodes[1], x: 1200 }] });
    const a = before.pins.get(unrealPinKey('node1', 'then'));
    const b = before.pins.get(unrealPinKey('node2', 'execute'));
    expect(a).toMatchObject({ x: 148, y: 182 });
    expect(b).toMatchObject({ x: 320, y: 207 });
    const bounds = graphBounds(before, after);
    expect(bounds.x).toBeLessThan(-70);
    expect(bounds.x + bounds.width).toBeGreaterThan(1200);
  });
});

describe('Unreal material instance comparisons', () => {
  it('compares authored values without conflating identically named layer parameters', () => {
    const before = unrealMaterialInstanceSchema.parse({ complete: true, parent: '/Game/M', parameters: [
      { kind: 'scalar', name: 'Roughness', association: 'Global', index: -1, value: '0.5' },
      { kind: 'scalar', name: 'Roughness', association: 'Layer', index: 0, value: '0.75' },
    ] });
    const after = unrealMaterialInstanceSchema.parse({ ...before, parameters: before.parameters.map((item, index) => index === 0 ? { ...item, value: '0.6' } : item) });
    expect(compareMaterialInstances(before, after)).toEqual([expect.objectContaining({ before: '0.5', after: '0.6' })]);
  });
});
