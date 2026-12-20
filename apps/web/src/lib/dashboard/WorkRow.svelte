<script lang="ts">
  import type { Snippet } from 'svelte';
  import { formatDateTime, formatRelativeTime } from '$lib/format-date';
  import WorkIcon from './WorkIcon.svelte';
  import '$lib/components/stretched-row-link.css';
  import '$lib/components/work-state-tones.css';

  let { kind, href, title, context, actor, occurredAt, state, timeline = false, action, fullRowLink = false, terminalStateColors = false }: {
    kind: string;
    href: string;
    title: string;
    context?: string | Snippet;
    actor?: string;
    occurredAt?: string;
    state?: string;
    timeline?: boolean;
    action?: Snippet;
    fullRowLink?: boolean;
    terminalStateColors?: boolean;
  } = $props();
</script>

<div class={timeline ? "work-row timeline" : "work-row"} class:stretched-row={fullRowLink}>
  <span class="icon-shell" class:actor-avatar={Boolean(actor)} aria-hidden="true">
    {#if actor}{actor.slice(0, 2).toUpperCase()}{:else}<WorkIcon {kind} />{/if}
  </span>
  <div class="work-copy">
    {#if actor}<p class="actor">{actor}</p>{/if}
    <a {href} class:stretched-row__link={fullRowLink}>{title}</a>
    {#if context}
      <p>{#if typeof context === 'string'}{context}{:else}{@render context()}{/if}</p>
    {/if}
  </div>
  {#if state}<span class="state" class:open={state === 'open'} data-work-terminal-state={terminalStateColors ? state : undefined}>{state}</span>{/if}
  {#if occurredAt}<time datetime={occurredAt} title={formatDateTime(occurredAt)}>{formatRelativeTime(occurredAt)}</time>{/if}
  {#if action}<div class="action" class:stretched-row__action={fullRowLink}>{@render action()}</div>{/if}
</div>

<style>
  .work-row { display: flex; align-items: start; min-width: 0; gap: var(--space-2); padding: var(--space-2) 0; font: var(--type-meta) var(--font-ui); }
  .icon-shell { display: grid; place-items: center; width: 23px; height: 23px; font-size: 15px; flex: none; color: var(--color-ink-2); }
  .timeline .icon-shell { position: relative; z-index: 1; margin-top: -2px; border-radius: 100%; border: var(--border-width) solid var(--color-line-1); background: var(--color-surface-3); font-size: 13px; }
  .timeline .actor-avatar { background: var(--color-signal-subtle); color: var(--color-signal-1); font: 650 var(--type-caption) var(--font-ui); }
  .work-copy .actor { margin: 0 0 2px; font-weight: 650; }
  .timeline { position: relative; }
  .timeline::before { position: absolute; top: 0; bottom: 0; left: 11px; border-left: var(--border-width) solid var(--color-line-2); content: ''; }
  .work-copy { flex: 1; min-width: 0; overflow-wrap: anywhere; }
  a {
    display: flex; align-items: center; width: fit-content; min-width: min(44px, 100%); min-height: 32px;
    color: var(--color-ink-1); font-weight: 650; text-decoration: none;
  }
  a:first-child { margin-top: calc(-1 * var(--space-1)); }
  @media (max-width: 640px), (pointer: coarse) {
    a { min-height: 44px; }
    a:first-child { margin-top: calc(-1 * var(--space-2)); }
  }
  a:hover { color: var(--color-signal-1); text-decoration: underline; text-underline-offset: 3px; }
  p { margin: 2px 0 0; color: var(--color-ink-2); font: var(--type-caption) var(--font-ui); }
  time { color: var(--color-ink-3); white-space: nowrap; font: var(--type-caption) var(--font-ui); }
  .state { border-radius: var(--radius-pill); padding: 2px 6px; background: var(--work-state-fill, var(--color-surface-3)); color: var(--work-state-ink, var(--color-ink-2)); text-transform: capitalize; font: 600 var(--type-caption) var(--font-ui); }
  .state.open { background: var(--color-signal-subtle); color: var(--color-signal-1); }
  .action { flex: none; align-self: center; }
  @media (max-width: 480px) {
    .work-row:has(time):has(.state) { display: grid; grid-template-columns: auto minmax(0, 1fr) auto; }
    .work-row:has(.state) time { grid-column: 2 / -1; }
    .work-row { gap: 4px var(--space-1); }
  }
</style>
