<script lang="ts" generics="Metric extends string">
  let { label, metric, points, latestLabel = 'at latest sample' }: {
    label: string;
    metric: Metric;
    points: ({ sampled_at: string } & Record<Metric, number>)[];
    latestLabel?: string;
  } = $props();

  const dayMS = 86_400_000;
  const number = new Intl.NumberFormat();
  const date = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium', timeZone: 'UTC' });
  const first = $derived(points[0]);
  const latest = $derived(points.at(-1));
  const maximum = $derived(Math.max(1, ...points.map((point) => point[metric])));

  // UTC days share a uniform scale. Missing days divide the paths rather
  // than implying what happened while no samples were collected.
  const segments = $derived.by(() => {
    if (!first || !latest) return [];
    const start = Math.floor(Date.parse(first.sampled_at) / dayMS);
    const finish = Math.floor(Date.parse(latest.sampled_at) / dayMS);
    const result: { day: number; x: number; y: number }[][] = [];
    let line: { day: number; x: number; y: number }[] = [];
    let previous: number | undefined;
    for (const point of points) {
      const day = Math.floor(Date.parse(point.sampled_at) / dayMS);
      if (previous !== undefined && day !== previous + 1) {
        result.push(line);
        line = [];
      }
      line.push({
        day,
        x: start === finish ? 300 : 5 + ((day - start) * 590) / (finish - start),
        y: 115 - (point[metric] * 110) / maximum,
      });
      previous = day;
    }
    if (line.length) result.push(line);
    return result;
  });
</script>

{#if first && latest}
  <section class="trend-panel" aria-label={`${label} trend`}>
    <header>
      <h2>{label}</h2>
      <p><strong>{number.format(latest[metric])}</strong> {latestLabel}</p>
    </header>
    <div class="plot" aria-hidden="true">
      <div class="scale"><span>{number.format(maximum)}</span><span>0</span></div>
      <svg viewBox="0 0 600 120" preserveAspectRatio="none" focusable="false" aria-hidden="true">
        <path class="gridline" vector-effect="non-scaling-stroke" d="M5 5H595M5 60H595M5 115H595" />
        {#each segments as line (line[0]?.day)}
          {#if line.length > 1}
            <polyline vector-effect="non-scaling-stroke" points={line.map(({ x, y }) => `${x},${y}`).join(' ')} />
          {:else if line[0]}
            <path class="sample-dot" vector-effect="non-scaling-stroke" d={`M${line[0].x} ${line[0].y}h.01`} />
          {/if}
        {/each}
      </svg>
    </div>
    <div class="dates" aria-hidden="true">
      <span>{date.format(new Date(first.sampled_at))}</span>
      {#if latest !== first}<span>{date.format(new Date(latest.sampled_at))}</span>{/if}
    </div>
  </section>
{/if}

<style>
  .trend-panel {
    min-width: 0; padding: var(--space-4); background: var(--color-surface-1);
    border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-panel);
  }
  header { display: flex; align-items: baseline; justify-content: space-between; flex-wrap: wrap; gap: var(--space-2); margin-bottom: var(--space-3); }
  h2, p { margin: 0; }
  p { color: var(--color-ink-2); }
  strong { color: var(--color-ink-1); }
  .plot { display: grid; grid-template-columns: auto minmax(0, 1fr); gap: var(--space-2); }
  .scale { display: flex; flex-direction: column; justify-content: space-between; }
  svg { display: block; width: 100%; height: 8rem; overflow: hidden; }
  polyline { stroke: var(--color-signal-1); stroke-width: 2px; fill: none; }
  .gridline { stroke: var(--color-line-1); fill: none; }
  .sample-dot { stroke: var(--color-signal-1); stroke-width: 6px; stroke-linecap: round; }
  .dates { margin-top: var(--space-1); display: flex; justify-content: space-between; gap: var(--space-2); }
  .dates, .scale { color: var(--color-ink-2); font-size: .8rem; }
</style>
