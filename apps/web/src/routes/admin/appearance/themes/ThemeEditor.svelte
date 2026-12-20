<script lang="ts">
  import { ranges, type Palette, type Theme } from '$lib/api/themes';
  let { theme = $bindable() }: { theme: Theme } = $props();
  const variants = ['light','dark'] as const;
  const colorKeys = Object.keys(theme.light) as (keyof Palette)[];
  const channels = Object.keys(ranges) as (keyof typeof ranges)[];
  const labels = {spacing:'Spacing (%)',border:'Borders (px)',radius:'Corner radius (px)',shadow:'Shadow (%)',opacity:'Overlay opacity (%)'};
</script>

<label>Theme name<input maxlength="48" required bind:value={theme.name} /></label>
<div class="editor">
  {#each variants as mode}
    <fieldset>
      <legend>{mode} colors</legend>
      {#each colorKeys as token}
        <label><input type="color" aria-label={mode+' '+token} bind:value={theme[mode][token]} />
          {token}<code>{theme[mode][token]}</code></label>
      {/each}
    </fieldset>
  {/each}
  <fieldset>
    <legend>Interface</legend>
    <label>Typeface<select bind:value={theme.font}>
      <option value="jakarta">Jakarta</option><option value="system">System</option>
      <option value="serif">Serif</option><option value="mono">Mono</option>
    </select></label>
    {#each channels as key}
      <label class="slider">{labels[key]} <output>{theme[key]}</output>
        <input type="range" min={ranges[key][0]} max={ranges[key][1]} bind:value={theme[key]} />
      </label>
    {/each}
  </fieldset>
</div>
<style>
  .editor { display:grid; grid-template-columns:repeat(auto-fit,minmax(min(210px,100%),1fr)); gap:var(--space-4); }
  fieldset { min-width:0; margin:0; padding:var(--space-3); border:var(--border-width) solid var(--color-line-1); border-radius:var(--radius-panel); }
  legend { font-weight:700; text-transform:capitalize; }
  label { display:flex; align-items:center; gap:var(--space-2); flex-wrap:wrap; text-transform:capitalize; }
  fieldset label { margin-block:var(--space-2); }
  input[type='color'] { width:32px; height:30px; background:transparent; border:0; cursor:pointer; }
  code,output,select { margin-left:auto; }
  input[type='range'] { width:100%; }
</style>
