<script lang="ts">
  import { tick } from 'svelte';
  import { fetchProfileContributions, type ContributionPage } from '$lib/api/profile-contributions';

  let { username, owner = false }: { username: string; owner?: boolean } = $props();
  const headingId = $props.id();
  let calendar = $state<ContributionPage>();
  let timeline = $state<ContributionPage>();
  let month = $state('');
  let error = $state('');
  let loading = $state(true);
  let retry = $state(0);
  let focused = $state('');
  let scroller = $state<HTMLDivElement>();
  let scope = '';

  const dateFormat = new Intl.DateTimeFormat(undefined, { dateStyle: 'full', timeZone: 'UTC' });
  const itemDate = new Intl.DateTimeFormat(undefined, { day: 'numeric', month: 'short', timeZone: 'UTC' });
  const monthFormat = new Intl.DateTimeFormat(undefined, { month: 'long', year: 'numeric', timeZone: 'UTC' });
  const monthLabel = new Intl.DateTimeFormat(undefined, { month: 'short', timeZone: 'UTC' });
  const parse = (day: string) => new Date(`${day}T00:00:00Z`);
  const formatMonth = (value: string) => monthFormat.format(parse(`${value}-01`));
  const labels = {
    lore_revision: 'Recorded Lore revision', issue_opened: 'Opened issue',
    pull_request_opened: 'Opened pull request', pull_request_reviewed: 'Submitted pull request review',
  } as const;

  $effect(() => {
    const key = JSON.stringify([username, owner]);
    const selected = month;
    void retry;
    const controller = new AbortController();
    if (key !== scope) {
      scope = key;
      calendar = undefined;
      focused = '';
    }
    loading = true;
    error = '';
    timeline = undefined;
    void fetchProfileContributions({ username, owner, month: selected, signal: controller.signal }).then(async (result) => {
      if (controller.signal.aborted) return;
      const firstLoad = !calendar;
      calendar = result;
      timeline = result;
      if (firstLoad) {
        focused = result.through;
        await tick();
        if (!controller.signal.aborted && scroller) scroller.scrollLeft = scroller.scrollWidth;
      }
    }).catch(() => {
      if (!controller.signal.aborted) error = 'Could not load contribution activity.';
    }).finally(() => {
      if (!controller.signal.aborted) loading = false;
    });
    return () => controller.abort();
  });

  const graph = $derived.by(() => {
    if (!calendar) return { days: [], months: [], weeks: 0, total: 0 };
    const { from, through } = calendar;
    const recorded = new Map(calendar.days.map((day) => [day.date, day.count]));
    const start = parse(from);
    const weekday = (start.getUTCDay() + 6) % 7;
    const days: { date: string; count: number; col: number; row: number }[] = [];
    const months: { label: string; col: number }[] = [];
    for (let day = start, i = weekday; day.toISOString().slice(0, 10) <= through && days.length < 365; day = new Date(day.valueOf() + 86400000), i++) {
      const date = day.toISOString().slice(0, 10);
      const col = Math.floor(i / 7) + 1;
      if (day.getUTCDate() === 1 && (!months.length || col - (months.at(-1)?.col ?? 0) >= 3)) months.push({ label: monthLabel.format(day), col });
      days.push({ date, count: recorded.get(date) ?? 0, col, row: i % 7 + 1 });
    }
    return { days, months, weeks: days.at(-1)?.col ?? 0, total: days.reduce((total, day) => total + day.count, 0) };
  });

  const activeMonth = $derived(month || calendar?.month || '');
  function moveMonth(amount: number) {
    if (!activeMonth || !calendar) return;
    const date = parse(`${activeMonth}-01`);
    date.setUTCMonth(date.getUTCMonth() + amount);
    const target = date.toISOString().slice(0, 7);
    if (target >= calendar.from.slice(0, 7) && target <= calendar.through.slice(0, 7)) month = target;
  }

  function setMonth(date: string) {
    focused = date;
    const selected = date.slice(0, 7);
    if (selected !== activeMonth) month = selected;
  }

  async function stepDay(event: KeyboardEvent, position: number) {
    const step: Record<string, number> = { ArrowLeft: -7, ArrowRight: 7, ArrowUp: -1, ArrowDown: 1 };
    const shift = step[event.key];
    if (shift === undefined && event.key !== 'Home' && event.key !== 'End') return;
    event.preventDefault();
    const index = event.key === 'Home' ? 0 : event.key === 'End' ? graph.days.length - 1 : position + (shift ?? 0);
    const next = graph.days[Math.max(0, Math.min(index, graph.days.length - 1))];
    if (!next) return;
    focused = next.date;
    await tick();
    scroller?.querySelector<HTMLButtonElement>(`[data-date="${next.date}"]`)?.focus();
  }

  const level = (count: number) => count === 0 ? 0 : count < 3 ? 1 : count < 6 ? 2 : count < 10 ? 3 : 4;
</script>

<section class="contributions" aria-labelledby={headingId}>
  <header>
    <h2 id={headingId}>Contributions</h2>
    <p>Recorded web Lore revisions, issues and pull requests opened, and submitted reviews. Direct native Lore activity is not counted because it cannot be attributed to an account reliably.</p>
    {#if owner}<p>Your view includes private repositories you can still access. Visitors see only public contributions after you publish your profile.</p>{/if}
  </header>
  {#if calendar}
    <p><strong>{graph.total.toLocaleString()}</strong> recorded contributions in the last 365 days (UTC)</p>
    <div class="scroller" bind:this={scroller}>
      <div class="graph" style:--weeks={graph.weeks}>
        <div class="months" aria-hidden="true">
          {#each graph.months as label (label.col)}<span style:grid-column={label.col}>{label.label}</span>{/each}
        </div>
        <div class="cells" role="toolbar" aria-label="Contribution days; use arrow keys to move and Enter to show a month">
          {#each graph.days as day, i (day.date)}
            {@const summary = `${dateFormat.format(parse(day.date))}: ${day.count} recorded ${day.count === 1 ? 'contribution' : 'contributions'}`}
            <button type="button" class="day" data-date={day.date} data-level={level(day.count)}
              tabindex={focused === day.date ? 0 : -1} style:grid-column={day.col} style:grid-row={day.row}
              aria-label={summary} title={summary} onclick={() => setMonth(day.date)} onkeydown={(event) => { void stepDay(event, i); }}></button>
          {/each}
        </div>
      </div>
    </div>
    <p class="legend">Fewer <span data-level="0"></span><span data-level="1"></span><span data-level="2"></span><span data-level="3"></span><span data-level="4"></span> More</p>
    <div class="month-nav">
      <h3>{formatMonth(activeMonth)}</h3>
      <button type="button" disabled={activeMonth <= calendar.from.slice(0, 7)} onclick={() => moveMonth(-1)}>Previous month</button>
      <button type="button" disabled={activeMonth >= calendar.through.slice(0, 7)} onclick={() => moveMonth(1)}>Next month</button>
    </div>
  {/if}
  {#if loading}
    <p role="status">Loading contributions…</p>
  {:else if error}
    <p role="alert">{error}</p>
    <button type="button" onclick={() => { retry++; }}>Retry contributions</button>
  {:else if timeline}
    {#if timeline.items.length === 0}
      <p>No recorded contributions in this month.</p>
    {:else}
      <ol aria-label="Monthly contributions">
        {#each timeline.items as event (event.id)}
          <li>
            <time datetime={event.occurred_at}>{itemDate.format(new Date(event.occurred_at))}</time>
            <div><span>{labels[event.kind]}</span> <a href={event.href}>{event.title || event.repository}</a> <small>{event.repository}</small></div>
          </li>
        {/each}
      </ol>
      {#if timeline.has_more}<p>Showing the latest 50 activities this month. The calendar still counts all recorded contributions in its date range.</p>{/if}
    {/if}
  {/if}
</section>

<style>
  .contributions { min-width: 0; display: grid; gap: var(--space-3); color: var(--color-ink-2); }
  h2, h3, p, ol { margin: 0; }
  h2, h3, strong { color: var(--color-ink-1); }
  header { display: grid; gap: var(--space-2); }
  .scroller { min-width: 0; overflow-x: auto; padding: var(--space-1); }
  .graph { min-width: max-content; --cell: 10px; --gap: 3px; }
  .months, .cells { display: grid; grid-template-columns: repeat(var(--weeks), var(--cell)); gap: var(--gap); width: max-content; }
  .months { margin-bottom: var(--space-1); font: var(--type-caption) var(--font-ui); }
  .cells { grid-template-rows: repeat(7, var(--cell)); }
  .day, .legend span { width: var(--cell, 10px); height: var(--cell, 10px); border-radius: 2px; border: none; padding: 0; background: var(--contribution-color); }
  .day { cursor: pointer; }
  .day:focus-visible { outline: 2px solid var(--color-ink-1); outline-offset: 1px; z-index: 1; }
  [data-level='0'] { --contribution-color: var(--color-surface-3); }
  [data-level='1'] { --contribution-color: color-mix(in oklab, var(--color-signal-1) 30%, var(--color-surface-3)); }
  [data-level='2'] { --contribution-color: color-mix(in oklab, var(--color-signal-1) 55%, var(--color-surface-3)); }
  [data-level='3'] { --contribution-color: color-mix(in oklab, var(--color-signal-1) 78%, var(--color-surface-3)); }
  [data-level='4'] { --contribution-color: var(--color-signal-1); }
  .legend, .month-nav { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2); }
  .month-nav h3 { margin-inline-end: auto; }
  button:not(.day) { padding: var(--space-1) var(--space-2); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); background: var(--color-surface-2); color: var(--color-ink-1); font: inherit; }
  ol { padding-inline-start: 0; list-style: none; display: grid; min-width: 0; }
  li { display: grid; grid-template-columns: 4.15rem minmax(0, 1fr); gap: var(--space-2); border-block-start: var(--border-width) solid var(--color-line-1); padding-block: var(--space-2); overflow-wrap: anywhere; }
  li small { display: block; }
  a { color: var(--color-signal-1); }
</style>
