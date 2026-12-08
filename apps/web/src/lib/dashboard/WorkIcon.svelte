<script lang="ts">
  let { kind }: { kind: string } = $props();
</script>

<svg viewBox="0 0 24 24" aria-hidden="true" focusable="false">
  {#if kind === 'home'}
    <path d="m3 11 9-8 9 8M5 10v10h14V10m-10 10v-6h6v6" />
  {:else if kind === 'repository' || kind === 'repositories'}
    <path d="M5 4h14v15H7a2 2 0 0 0 0 4m12-4v4H7a2 2 0 0 1 0-4m-2 1V4m4 4h6" transform="translate(0 -1)" />
  {:else if kind.includes('comment')}
    <path d="M3 4h18v13H9l-6 4zM7 9h10m-10 4h6" />
  {:else if kind === 'pull_request_reviewed'}
    <path d="M5 3h14v18H5zM8 12l3 3 5-6M8 6h8" />
  {:else if kind === 'issue' || kind === 'issues' || kind.startsWith('issue')}
    <circle cx="12" cy="12" r="9" /><path d="M12 7v6m0 4h.01" />
  {:else if kind === 'pull' || kind === 'pulls' || kind.startsWith('pull') || kind.startsWith('review')}
    <circle cx="6" cy="5" r="2.5" /><circle cx="6" cy="19" r="2.5" /><circle cx="18" cy="19" r="2.5" /><path d="M6 7.5v9m12 0V9a4 4 0 0 0-4-4h-1m1-2-2 2 2 2" />
  {:else if kind === 'collapse'}
    <rect x="3" y="4" width="18" height="16" rx="2" /><path d="M9 4v16m7-11-3 3 3 3" />
  {:else if kind === 'expand'}
    <rect x="3" y="4" width="18" height="16" rx="2" /><path d="M9 4v16m5-11 3 3-3 3" />
  {:else if kind === 'notifications'}
    <path d="M18 8a6 6 0 0 0-12 0v4c0 2.5-2 4-2 4h16s-2-1.5-2-4zM10 20a2 2 0 0 0 4 0" />
  {:else if kind === 'todo'}
    <path d="M9 4H4v16h16v-8M8 11l4 4 8-9" />
  {:else if kind === 'check'}
    <path d="m5 12 4 4L19 6" />
  {:else if kind === 'organisations'}
    <circle cx="12" cy="6" r="3" /><circle cx="6" cy="18" r="3" /><circle cx="18" cy="18" r="3" /><path d="m10 8-3 7m7-7 3 7m-8 3h6" />
  {:else if kind === 'milestones'}
    <path d="M5 21V4m0 1h14l-4 4 4 4H5" />
  {:else if kind === 'star'}
    <path d="m12 3 2.8 5.7 6.2.9-4.5 4.4 1 6.2-5.5-2.9-5.5 2.9 1-6.2L3 9.6l6.2-.9z" />
  {:else if kind.includes('branch') || kind.includes('revision')}
    <circle cx="6" cy="5" r="2.5" /><circle cx="6" cy="19" r="2.5" /><circle cx="18" cy="5" r="2.5" /><path d="M6 7.5v9m12-9a6 6 0 0 1-6 6H6" />
  {:else if kind.includes('member')}
    <circle cx="10" cy="7" r="4" /><path d="M3 21v-2a7 7 0 0 1 14 0v2m3-12v6m-3-3h6" />
  {:else}
    <path d="M3 12a9 9 0 1 1 2.5 6.2M3 5v7h7m2-5v5l3 2" />
  {/if}
</svg>

<style>
  svg { display: block; width: 1em; height: 1em; flex: none; fill: none; stroke: currentColor; stroke-width: 1.7; stroke-linecap: round; stroke-linejoin: round; }
</style>
