<script lang="ts">
  import type { NodeConflictField } from '$lib/repositories/unreal-node-conflicts';
  import {
    compareUnrealGraphs, graphBounds, graphCardWidth, graphLayout, unrealEdgeKey, unrealPinKey,
    type GraphBounds, type GraphLayout, type UnrealGraph, type UnrealGraphNode, type UnrealGraphs,
  } from '$lib/repositories/unreal-graphs';

  let { before, after, comparison = false, beforeMissing = false, afterMissing = false, conflictReview = false, nodeConflicts }: {
    before?: UnrealGraphs; after?: UnrealGraphs; comparison?: boolean; beforeMissing?: boolean; afterMissing?: boolean; conflictReview?: boolean;
    nodeConflicts?: ReadonlyMap<string, ReadonlyMap<string, readonly NodeConflictField[]>>;
  } = $props();
  const graphChoiceId = $props.id();
  let selectedGraph = $state('');
  let selectedNode = $state('');
  let camera = $state<GraphBounds>();
  let drag: { pointer: number; x: number; y: number; view: GraphBounds; scale: number } | undefined;

  const choices = $derived.by(() => {
    const rows = new Map<string, UnrealGraph>();
    for (const graph of before?.entries ?? []) rows.set(graph.id, graph);
    for (const graph of after?.entries ?? []) rows.set(graph.id, graph);
    return [...rows.values()].sort((a, b) => Number(nodeConflicts?.has(b.id) ?? false) - Number(nodeConflicts?.has(a.id) ?? false) || a.name.localeCompare(b.name) || a.id.localeCompare(b.id));
  });
  const graphId = $derived(choices.some((g) => g.id === selectedGraph) ? selectedGraph : (choices[0]?.id ?? ''));
  const conflictNodes = $derived(nodeConflicts?.get(graphId));
  const selectedConflicts = $derived(conflictNodes?.get(selectedNode));
  const oldGraph = $derived(before?.entries.find((g) => g.id === graphId));
  const newGraph = $derived(after?.entries.find((g) => g.id === graphId));
  const oldLayout = $derived(graphLayout(oldGraph));
  const newLayout = $derived(graphLayout(newGraph));
  // A missing revision is an actual addition/deletion, unlike an undecodable side.
  const canCompare = $derived(comparison && (beforeMissing || before?.complete === true) && (afterMissing || after?.complete === true));
  const delta = $derived(canCompare || (comparison && oldGraph && newGraph)
    ? compareUnrealGraphs(oldGraph, newGraph, canCompare) : undefined);
  const frame = $derived(graphBounds(oldLayout, newLayout));
  const view = $derived(camera ?? frame);
  const viewBox = $derived(`${view.x} ${view.y} ${view.width} ${view.height}`);
  const nodes = $derived.by(() => {
    const rows = new Map<string, UnrealGraphNode>();
    for (const n of oldGraph?.nodes ?? []) rows.set(n.id, n);
    for (const n of newGraph?.nodes ?? []) rows.set(n.id, n);
    return [...rows.values()].sort((a, b) => Number(conflictNodes?.has(b.id) ?? false) - Number(conflictNodes?.has(a.id) ?? false) || Number(delta?.nodes.has(b.id) ?? false) - Number(delta?.nodes.has(a.id) ?? false) || a.title.localeCompare(b.title));
  });

  function chooseGraph(value: string) {
    selectedGraph = value;
    selectedNode = '';
    camera = undefined;
  }
  function selectNode(id: string) {
    selectedNode = id;
    if (!id) return;
    const left = oldLayout.cards.find((c) => c.node.id === id);
    const right = newLayout.cards.find((c) => c.node.id === id);
    const cards = [left, right].filter((c) => c !== undefined);
    const bounds = graphBounds({ cards, pins: new Map() });
    camera = bounds;
  }
  function zoom(factor: number, point?: { x: number; y: number }) {
    // Use one scale for both axes so a cursor anchor stays fixed, including
    // when the browser letterboxes a graph to fit a differently shaped pane.
    const minimum = Math.min(1, Math.max(220 / view.width, 160 / view.height));
    const maximum = Math.max(1, Math.min(frame.width * 3 / view.width, frame.height * 3 / view.height));
    const scale = Math.min(maximum, Math.max(minimum, factor));
    const anchor = point ?? { x: view.x + view.width / 2, y: view.y + view.height / 2 };
    camera = {
      x: anchor.x + (view.x - anchor.x) * scale,
      y: anchor.y + (view.y - anchor.y) * scale,
      width: view.width * scale,
      height: view.height * scale,
    };
  }
  function wheelZoom(svg: SVGSVGElement) {
    function onWheel(event: WheelEvent) {
      // Keep ordinary page scroll over the graph and leave all wheel gestures
      // outside it to the browser. A non-passive listener is needed for zoom.
      if (!event.ctrlKey || !event.cancelable) return;
      const transform = svg.getScreenCTM();
      if (!transform) return;
      const anchor = new DOMPoint(event.clientX, event.clientY).matrixTransform(transform.inverse());
      if (!Number.isFinite(anchor.x) || !Number.isFinite(anchor.y)) return;
      event.preventDefault();
      const pixels = event.deltaY * (event.deltaMode === 1 ? 16 : event.deltaMode === 2 ? svg.clientHeight : 1);
      zoom(Math.exp(Math.max(-240, Math.min(240, pixels)) * 0.003), anchor);
    }
    const options = { passive: false };
    svg.addEventListener('wheel', onWheel, options);
    return { destroy() { svg.removeEventListener('wheel', onWheel); } };
  }
  function pan(horizontal: number, vertical: number) {
    camera = { ...view, x: view.x + horizontal * view.width * .26, y: view.y + vertical * view.height * .26 };
  }
  function dragStart(event: PointerEvent) {
    if (event.pointerType === 'touch' || !event.isPrimary || event.button !== 0) return;
    const canvas = event.currentTarget as SVGSVGElement;
    const rect = canvas.getBoundingClientRect();
    if (!rect.width || !rect.height) return;
    drag = {
      pointer: event.pointerId, x: event.clientX, y: event.clientY, view: { ...view },
      scale: Math.max(view.width / rect.width, view.height / rect.height),
    };
    canvas.setPointerCapture(event.pointerId);
  }
  function dragMove(event: PointerEvent) {
    if (!drag || drag.pointer !== event.pointerId) return;
    camera = {
      ...drag.view,
      x: drag.view.x - (event.clientX - drag.x) * drag.scale,
      y: drag.view.y - (event.clientY - drag.y) * drag.scale,
    };
  }
  function dragEnd(event: PointerEvent) {
    if (drag?.pointer === event.pointerId) drag = undefined;
  }
  const shorten = (text: string, max: number) => Array.from(text).length > max ? `${Array.from(text).slice(0, max - 1).join('')}…` : text;
</script>

{#snippet diagram(label: string, graph: UnrealGraph | undefined, layout: GraphLayout)}
  <section class="pane" aria-label={label}>
    <h5>{label}</h5>
    {#if graph}
      <svg role="img" aria-label={`${label}: ${graph.name} graph`} viewBox={viewBox} class="graph" use:wheelZoom
        onpointerdown={dragStart} onpointermove={dragMove} onpointerup={dragEnd} onlostpointercapture={dragEnd}>
        <title>{graph.name}: {graph.nodes.length} nodes and {graph.edges.length} connections</title>
        {#each graph.edges as e (unrealEdgeKey(e))}
          {@const a = layout.pins.get(unrealPinKey(e.sourceNode, e.sourcePin))}
          {@const b = layout.pins.get(unrealPinKey(e.targetNode, e.targetPin))}
          {@const state = delta?.edges.get(unrealEdgeKey(e))}
          {#if a && b}
            {@const bend = Math.max(32, Math.min(140, Math.abs(b.x - a.x) * .48))}
            <path class="wire" class:added={state === 'added'} class:removed={state === 'removed'}
              data-wire-change={state} d={`M ${a.x} ${a.y} C ${a.x + bend} ${a.y}, ${b.x - bend} ${b.y}, ${b.x} ${b.y}`} />
          {/if}
        {/each}
        {#each layout.cards as card (card.node.id)}
          {@const state = delta?.nodes.get(card.node.id)}
          {@const conflict = conflictNodes?.has(card.node.id) ?? false}
          <g transform={`translate(${card.x} ${card.y})`} class="node" class:active={card.node.id === selectedNode}
            class:added={state === 'added'} class:removed={state === 'removed'} class:changed={state === 'changed'} class:moved={state === 'moved'}
            class:conflict data-node-conflict={conflict ? 'true' : undefined} data-node-change={state}>
            <title>{card.node.title}{conflict ? ' · conflicting edit' : ''}{state ? ` · ${state}` : ''}</title>
            <rect class="card" width={graphCardWidth} height={card.height} rx="8" />
            <text class="name" x="11" y="17">{shorten(card.node.title, 28)}</text>
            <text class="kind" x="11" y="33">{shorten(card.node.kind, 35)}</text>
            {#each card.node.pins as p (p.id)}
              {@const point = layout.pins.get(unrealPinKey(card.node.id, p.id))}
              {#if point}
                {@const input = p.direction === 'input'}
                <circle class="pin" cx={point.x - card.x} cy={point.y - card.y} r="4" />
                <text x={input ? 10 : graphCardWidth - 10} y={point.y - card.y + 3} text-anchor={input ? 'start' : 'end'} class="pin-label">{shorten(p.name, 15)}</text>
              {/if}
            {/each}
          </g>
        {/each}
      </svg>
    {:else}<p class="empty">This graph is not present on this side.</p>{/if}
  </section>
{/snippet}

{#snippet pinDetails(label: string, node: UnrealGraphNode | undefined)}
  <section aria-label={label}>
    {#if node}
      <strong>{label}: {node.title}</strong>
      <ul>{#each node.pins as p (p.id)}
        <li>{p.direction === 'input' ? 'In' : 'Out'} · <code>{p.name || '(unnamed)'}</code> · {p.type || 'Type not recorded'}{p.defaultValue !== null ? ` · Default: ${p.defaultValue}` : ''}</li>
      {/each}</ul>
      {#if node.pins.length === 0}<p>No pins recorded.</p>{/if}
    {:else}<p>{label}: node not present.</p>{/if}
  </section>
{/snippet}

<section class="viewer" aria-label={comparison ? 'Unreal graph comparison' : 'Unreal graph viewer'}>
  {#if choices.length === 0}
    <p role="status">No supported editor graphs could be decoded from {comparison ? 'these revisions' : 'this package'}.</p>
  {:else}
    {#if comparison && !canCompare}
      <p role="status">At least one revision could not be fully decoded. Only changes to shared decoded nodes or pins are marked. Missing nodes and wires are not classified.</p>
    {:else if !comparison && after?.complete === false}
      <p role="status">Showing recovered graph data. Some nodes, pins, or connections could not be decoded.</p>
    {/if}
    <div class="toolbar">
      <label for={graphChoiceId}>Graph</label>
      <select id={graphChoiceId} value={graphId} onchange={(e) => chooseGraph(e.currentTarget.value)}>
        {#each choices as row (row.id)}<option value={row.id}>{row.name} ({row.kind})</option>{/each}
      </select>
      <label>Find node
        <select value={selectedNode} onchange={(e) => selectNode(e.currentTarget.value)}>
          <option value="">Select a node</option>
          {#each nodes as row (row.id)}
            <option value={row.id}>{conflictNodes?.has(row.id) ? 'Conflict: ' : delta?.nodes.get(row.id) ? `${delta.nodes.get(row.id)}: ` : ''}{row.title}</option>
          {/each}
        </select>
      </label>
    </div>
    <fieldset class="toolbar controls">
      <legend>Graph navigation</legend>
      <button type="button" onclick={() => zoom(0.7)} aria-label="Zoom in">+</button>
      <button type="button" onclick={() => zoom(1 / 0.7)} aria-label="Zoom out">−</button>
      <button type="button" onclick={() => { camera = undefined; }}>Fit graph</button>
      <button type="button" onclick={() => pan(-1, 0)} aria-label="Pan left">←</button>
      <button type="button" onclick={() => pan(1, 0)} aria-label="Pan right">→</button>
      <button type="button" onclick={() => pan(0, -1)} aria-label="Pan up">↑</button>
      <button type="button" onclick={() => pan(0, 1)} aria-label="Pan down">↓</button>
    </fieldset>
    <p class="zoom-hint">Ctrl + scroll over the graph to zoom.</p>
    {#if delta}
      <p class="legend"><strong>Graph changes:</strong>
        {#if canCompare}
          <span class="added">{delta.added} added</span><span class="removed">{delta.removed} removed</span>
        {/if}
        <span class="changed">{delta.changed} changed</span><span class="moved">{delta.moved} moved</span>
        {#if canCompare}<span>{delta.edges.size} connection {delta.edges.size === 1 ? 'change' : 'changes'}</span>{/if}
      </p>
    {/if}
    {#if conflictNodes?.size}
      <section class="toolbar conflict-list" aria-label="Conflicting graph nodes">
        <strong>Conflicting nodes</strong>
        {#each nodes.filter((node) => conflictNodes?.has(node.id)) as node (node.id)}
          <button type="button" aria-pressed={selectedNode === node.id} onclick={() => selectNode(node.id)}>{node.title}</button>
        {/each}
      </section>
    {/if}
    <div class="panes" class:paired={comparison}>
      {#if comparison}{@render diagram(conflictReview ? 'Target branch' : 'Before', oldGraph, oldLayout)}{/if}
      {@render diagram(comparison ? (conflictReview ? 'Source branch' : 'After') : 'Graph view', newGraph, newLayout)}
    </div>
    {#if selectedConflicts?.length}
      <section aria-label="Conflicting fields" class="conflict-details">
        <h5>Conflicting fields</h5>
        <ul>{#each selectedConflicts as field}
          <li><strong>{field.label}</strong> · Common ancestor: <code>{field.ancestor ?? 'None'}</code> · Target: <code>{field.target ?? 'None'}</code> · Source: <code>{field.source ?? 'None'}</code></li>
        {/each}</ul>
      </section>
    {/if}
    {#if selectedNode}
      <div class="details" class:paired={comparison}>
        {#if comparison}{@render pinDetails('Before node pins', oldGraph?.nodes.find((n) => n.id === selectedNode))}{/if}
        {@render pinDetails(comparison ? 'After node pins' : 'Node pins', newGraph?.nodes.find((n) => n.id === selectedNode))}
      </div>
    {/if}
  {/if}
</section>

<style>
  .viewer { min-width: 0; display: grid; gap: var(--space-2); color: var(--color-ink-1); overflow-wrap: anywhere; }
  .toolbar, .legend { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2); min-width: 0; }
  button, select { font: inherit; color: inherit; border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); background: var(--color-surface-2); padding: var(--space-1) var(--space-2); max-width: min(100%, 28ch); }
  .controls { margin: 0; border: 0; padding: 0; }
  .zoom-hint { color: var(--color-ink-2); font: var(--type-caption) var(--font-ui); }
  legend { color: var(--color-ink-2); margin-block-end: var(--space-1); }
  label { display: flex; align-items: center; gap: var(--space-1); flex-wrap: wrap; min-width: 0; max-width: 100%; }
  .panes, .details { display: grid; grid-template-columns: minmax(0, 1fr); gap: var(--space-2); }
  @media (min-width: 760px) { .paired { grid-template-columns: repeat(2, minmax(0, 1fr)); } }
  .pane { border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); min-width: 0; }
  h5, p, ul { margin: 0; }
  h5, .empty, .details { padding: var(--space-2); }
  .graph { display: block; cursor: grab; user-select: none; width: 100%; height: clamp(18rem, 42vw, 29rem); background: radial-gradient(circle, var(--color-line-1) 1px, transparent 1px) 0 0 / 16px 16px, var(--color-canvas); border-radius: var(--radius-control); }
  .graph:active { cursor: grabbing; }
  .card { fill: var(--color-surface-3); stroke: var(--graph-tone, var(--color-line-2)); stroke-width: 2; }
  .node.conflict .card { stroke: var(--color-status-error); stroke-width: 4; }
  .conflict-list, .conflict-details { border: var(--border-width) solid var(--color-status-error); border-radius: var(--radius-control); padding: var(--space-2); }
  .node.active .card { stroke-width: 5; }
  .name, .kind, .pin-label { fill: var(--color-ink-1); font: 12px var(--font-ui); }
  .name { font-weight: 650; }
  .kind, .pin-label { fill: var(--color-ink-2); font-size: 10px; }
  .pin { fill: var(--color-signal-1); }
  .wire { fill: none; stroke: var(--graph-tone, var(--color-signal-1)); stroke-width: 2; }
  .wire.removed { stroke-dasharray: 6 4; }
  .added { --graph-tone: var(--color-signal-1); }
  .removed { --graph-tone: var(--color-status-error); }
  .changed { --graph-tone: var(--color-status-attention); }
  .moved { --graph-tone: var(--color-status-info); }
  .legend :is(.added, .removed, .changed, .moved) { padding-inline: .35em; border-inline-start: 3px solid var(--graph-tone); }
  ul { padding-inline-start: var(--space-5); max-height: 14rem; overflow: auto; }
</style>
