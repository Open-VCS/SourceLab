import type { UnrealGraph, UnrealGraphNode, UnrealGraphs, UnrealGraphPin } from './unreal-graphs';

type Value = string | number | null;
export type NodeConflictField = { label: string; ancestor: Value; target: Value; source: Value };
type GraphConflicts = ReadonlyMap<string, ReadonlyMap<string, readonly NodeConflictField[]>>;
const guid = /^(?:[a-f0-9]{32}|[a-f0-9]{8}(?:-[a-f0-9]{4}){3}-[a-f0-9]{12})$/i;
const blueprint = new Set(['Blueprint', 'Animation', 'Widget Blueprint']);

export function compareUnrealNodeConflicts(ancestor: UnrealGraphs, target: UnrealGraphs, source: UnrealGraphs): GraphConflicts {
  const found = new Map<string, ReadonlyMap<string, readonly NodeConflictField[]>>();
  const targetGraphs = index(target.entries);
  const sourceGraphs = index(source.entries);
  for (const before of ancestor.entries) {
    const left = targetGraphs.get(before.id);
    const right = sourceGraphs.get(before.id);
    if (!left || !right || !blueprint.has(before.kind) || before.kind !== left.kind || before.kind !== right.kind) continue;
    const nodes = compareGraph(before, left, right);
    if (nodes.size) found.set(before.id, nodes);
  }
  return found;
}

const index = <T extends { id: string }>(items: readonly T[]) => new Map(items.map((item) => [item.id, item]));
const observedNodeFields = [
  ['title', 'Node title'], ['kind', 'Node type'], ['x', 'Horizontal position'], ['y', 'Vertical position'],
] as const;
const observedPinFields = [
  ['name', 'name'], ['direction', 'direction'], ['type', 'type'], ['defaultValue', 'default value'],
] as const;

function compareGraph(ancestor: UnrealGraph, target: UnrealGraph, source: UnrealGraph) {
  const matches = new Map<string, NodeConflictField[]>();
  const targets = index(target.nodes);
  const sources = index(source.nodes);
  const incoming = [ancestor, target, source].map((graph) => incomingLinks(graph));
  for (const earlier of ancestor.nodes) {
    // A fallback export path or node title is not a stored Unreal identity.
    if (!guid.test(earlier.id)) continue;
    const left = targets.get(earlier.id);
    const right = sources.get(earlier.id);
    if (!left || !right) continue;
    const fields: NodeConflictField[] = [];
    const compare = (label: string, base: Value, target: Value, source: Value) => {
      if (base !== target && base !== source && target !== source) fields.push({ label, ancestor: base, target, source });
    };
    for (const [key, label] of observedNodeFields) {
      const values = [earlier[key], left[key], right[key]];
      if (values.some((value) => value === null)) continue; // unread coordinates are not a changed value
      compare(label, earlier[key], left[key], right[key]);
    }
    const leftPins = index(left.pins);
    const rightPins = index(right.pins);
    for (const pin of earlier.pins) {
      if (!guid.test(pin.id)) continue;
      const leftPin = leftPins.get(pin.id);
      const rightPin = rightPins.get(pin.id);
      if (!leftPin || !rightPin) continue;
      const name = pin.name || '(unnamed pin)';
      for (const [key, label] of observedPinFields) {
        compare(`${name}: ${label}`, pin[key], leftPin[key], rightPin[key]);
      }
      if (pin.direction !== 'input' || leftPin.direction !== 'input' || rightPin.direction !== 'input') continue;
      const key = JSON.stringify([earlier.id, pin.id]);
      const a = incoming[0]?.get(key);
      const t = incoming[1]?.get(key);
      const s = incoming[2]?.get(key);
      // Require exactly one decoded endpoint in all three revisions. Absence
      // or partial lists cannot prove a rewire, nor should a valid fan-in.
      if (a?.length === 1 && t?.length === 1 && s?.length === 1) {
        if (a[0]?.key !== t[0]?.key && a[0]?.key !== s[0]?.key && t[0]?.key !== s[0]?.key) {
          fields.push({
            label: `${name}: incoming connection`, ancestor: a[0]?.label ?? null,
            target: t[0]?.label ?? null, source: s[0]?.label ?? null,
          });
        }
      }
    }
    if (fields.length) matches.set(earlier.id, fields);
  }
  return matches;
}

function incomingLinks(graph: UnrealGraph) {
  const nodes = index(graph.nodes);
  const endpoints = new Map<string, Array<{ key: string; label: string }>>();
  const pinLabel = (node: UnrealGraphNode, pin: UnrealGraphPin) => `${node.title} · ${pin.name || '(unnamed)'}`;
  for (const edge of graph.edges) {
    if (!guid.test(edge.sourceNode) || !guid.test(edge.sourcePin)) continue;
    const node = nodes.get(edge.sourceNode);
    const pin = node?.pins.find((item) => item.id === edge.sourcePin);
    if (!node || !pin) continue;
    const key = JSON.stringify([edge.targetNode, edge.targetPin]);
    const values = endpoints.get(key) ?? [];
    values.push({ key: JSON.stringify([edge.sourceNode, edge.sourcePin]), label: pinLabel(node, pin) });
    endpoints.set(key, values);
  }
  return endpoints;
}
