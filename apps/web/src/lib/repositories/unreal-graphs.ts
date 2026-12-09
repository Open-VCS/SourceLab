import { z } from 'zod';

const assetText = z.string().max(360);
const id = assetText.min(1);
const coordinate = z.number().int().min(-2_147_483_648).max(2_147_483_647).nullable();
const pin = z.object({
  id, name: assetText, direction: z.enum(['input', 'output']), type: assetText, defaultValue: assetText.nullable(),
});
const node = z.object({
  id, title: assetText, kind: assetText, x: coordinate, y: coordinate, pins: z.array(pin).max(64),
});
const edge = z.object({ sourceNode: id, sourcePin: id, targetNode: id, targetPin: id });
const graph = z.object({ id, name: assetText, kind: assetText, nodes: z.array(node).max(256), edges: z.array(edge).max(1024) });

export type UnrealGraph = z.infer<typeof graph>;
export type UnrealGraphNode = z.infer<typeof node>;
export type UnrealGraphPin = z.infer<typeof pin>;
export type UnrealGraphEdge = z.infer<typeof edge>;

export const unrealPinKey = (nodeId: string, pinId: string) => JSON.stringify([nodeId, pinId]);
export const unrealEdgeKey = (e: UnrealGraphEdge) => JSON.stringify([e.sourceNode, e.sourcePin, e.targetNode, e.targetPin]);

export const unrealGraphsSchema = z.object({ complete: z.boolean(), entries: z.array(graph).max(24) }).superRefine(({ entries }, ctx) => {
  let totalNodes = 0;
  let totalPins = 0;
  let totalEdges = 0;
  const graphIds = new Set<string>();
  const reject = (message: string) => ctx.addIssue({ code: 'custom', message });
  for (const item of entries) {
    if (graphIds.has(item.id)) return reject('Duplicate Unreal graph');
    graphIds.add(item.id);
    totalNodes += item.nodes.length;
    totalEdges += item.edges.length;
    const nodeIds = new Set<string>();
    const pins = new Map<string, UnrealGraphPin>();
    for (const member of item.nodes) {
      if (nodeIds.has(member.id)) return reject('Duplicate Unreal graph node');
      nodeIds.add(member.id);
      totalPins += member.pins.length;
      for (const p of member.pins) {
        const key = unrealPinKey(member.id, p.id);
        if (pins.has(key)) return reject('Duplicate Unreal graph pin');
        pins.set(key, p);
      }
    }
    const links = new Set<string>();
    for (const link of item.edges) {
      const key = unrealEdgeKey(link);
      if (links.has(key) || pins.get(unrealPinKey(link.sourceNode, link.sourcePin))?.direction !== 'output' ||
        pins.get(unrealPinKey(link.targetNode, link.targetPin))?.direction !== 'input') return reject('Invalid Unreal graph connection');
      links.add(key);
    }
    if (totalNodes > 512 || totalPins > 4096 || totalEdges > 2048) return reject('Unreal graph preview exceeds its display budget');
  }
});
export type UnrealGraphs = z.infer<typeof unrealGraphsSchema>;
export type UnrealGraphChange = 'added' | 'removed' | 'changed' | 'moved';
export type UnrealGraphDelta = {
  nodes: Map<string, UnrealGraphChange>;
  edges: Map<string, 'added' | 'removed'>;
  added: number; removed: number; changed: number; moved: number;
};

export function compareUnrealGraphs(before?: UnrealGraph, after?: UnrealGraph, complete = true): UnrealGraphDelta {
  const nodes = new Map<string, UnrealGraphChange>();
  const edges = new Map<string, 'added' | 'removed'>();
  const left = new Map(before?.nodes.map((n) => [n.id, n]));
  const right = new Map(after?.nodes.map((n) => [n.id, n]));
  const leftEdges = new Map(before?.edges.map((e) => [unrealEdgeKey(e), e]));
  const rightEdges = new Map(after?.edges.map((e) => [unrealEdgeKey(e), e]));
  const rewired = new Set<string>();
  const mark = (e: UnrealGraphEdge, kind: 'added' | 'removed') => {
    edges.set(unrealEdgeKey(e), kind);
    rewired.add(e.sourceNode);
    rewired.add(e.targetNode);
  };
  if (complete) {
    for (const [key, value] of leftEdges) if (!rightEdges.has(key)) mark(value, 'removed');
    for (const [key, value] of rightEdges) if (!leftEdges.has(key)) mark(value, 'added');
  }
  for (const [key, n] of left) {
    const other = right.get(key);
    if (!other) {
      if (complete) nodes.set(key, 'removed');
      continue;
    }
    const otherPins = new Map(other.pins.map((p) => [p.id, p]));
    const changedPins = complete ? JSON.stringify(n.pins) !== JSON.stringify(other.pins) : n.pins.some((p) => {
      const shared = otherPins.get(p.id);
      return shared !== undefined && JSON.stringify(p) !== JSON.stringify(shared);
    });
    if (rewired.has(key) || n.title !== other.title || n.kind !== other.kind || changedPins) nodes.set(key, 'changed');
    else if ((n.x !== null && other.x !== null && n.x !== other.x) ||
      (n.y !== null && other.y !== null && n.y !== other.y)) nodes.set(key, 'moved');
  }
  if (complete) for (const key of right.keys()) if (!left.has(key)) nodes.set(key, 'added');
  const delta = { nodes, edges, added: 0, removed: 0, changed: 0, moved: 0 };
  for (const state of nodes.values()) delta[state]++;
  return delta;
}

export const graphCardWidth = 218;
export const graphHeaderHeight = 42;
export const graphPinHeight = 19;
export type GraphPoint = { x: number; y: number };
export type GraphBounds = { x: number; y: number; width: number; height: number };
export type GraphCard = { node: UnrealGraphNode; x: number; y: number; height: number };
export type GraphLayout = { cards: readonly GraphCard[]; pins: ReadonlyMap<string, GraphPoint> };

export function graphLayout(graph?: UnrealGraph): GraphLayout {
  const pins = new Map<string, GraphPoint>();
  const cards: GraphCard[] = [];
  const present = graph?.nodes.filter((n) => n.x !== null && n.y !== null) ?? [];
  const maxX = Math.max(0, ...present.map((n) => n.x ?? 0));
  const minY = Math.min(0, ...present.map((n) => n.y ?? 0));
  const maxY = Math.max(0, ...present.map((n) => n.y ?? 0));
  let column = 0;
  let rowHeight = 0;
  let fallbackY = present.length > 0 ? maxY + 1300 : 0;
  for (const n of graph?.nodes ?? []) {
    const actualPosition = n.x !== null && n.y !== null;
    // Unsaved coordinates affect only presentation, never the stored graph or diff.
    const materialOutput = n.kind === 'MaterialOutput' && !actualPosition;
    const x = n.x !== null && n.y !== null ? n.x : materialOutput ? maxX + graphCardWidth + 110 : column * (graphCardWidth + 60);
    const y = n.x !== null && n.y !== null ? n.y : materialOutput ? (minY + maxY) / 2 : fallbackY;
    let inputs = 0;
    let outputs = 0;
    for (const p of n.pins) {
      const input = p.direction === 'input';
      const row = input ? inputs++ : outputs++;
      pins.set(unrealPinKey(n.id, p.id), { x: x + (input ? 0 : graphCardWidth), y: y + graphHeaderHeight + row * graphPinHeight + 10 });
    }
    const height = graphHeaderHeight + Math.max(1, inputs, outputs) * graphPinHeight + 8;
    cards.push({ node: n, x, y, height });
    if (!actualPosition && !materialOutput) {
      rowHeight = Math.max(rowHeight, height);
      if (++column === 4) {
        column = 0;
        fallbackY += rowHeight + 45;
        rowHeight = 0;
      }
    }
  }
  return { cards, pins };
}

export function graphBounds(left: GraphLayout, right?: GraphLayout): GraphBounds {
  const nodes = [...left.cards, ...(right?.cards ?? [])];
  if (!nodes.length) return { x: 0, y: 0, width: 640, height: 360 };
  const x = Math.min(...nodes.map((n) => n.x)) - 48;
  const y = Math.min(...nodes.map((n) => n.y)) - 48;
  return {
    x, y, width: Math.max(360, Math.max(...nodes.map((n) => n.x + graphCardWidth)) + 48 - x),
    height: Math.max(230, Math.max(...nodes.map((n) => n.y + n.height)) + 48 - y),
  };
}
