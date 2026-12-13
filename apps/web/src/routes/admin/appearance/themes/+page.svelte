<script lang="ts">
  import { goto } from '$app/navigation';
  import { fetchInstanceConfiguration, updateInstanceConfiguration } from '$lib/api/instance-configuration';
  import { catalogSchema, themeSchema, type Theme, type Catalog } from '$lib/api/themes';
  import { authState, initialiseAuth } from '$lib/auth.svelte';
  import { refreshInstanceInfo } from '$lib/instance-info.svelte';
  import { builtins, sourceLab } from '$lib/themes';
  import ThemeEditor from './ThemeEditor.svelte';
  import ThemePreview from './ThemePreview.svelte';

  initialiseAuth();
  let draft = $state<Catalog>();
  let revision = $state('');
  let selected = $state('');
  let scheme = $state('system');
  let motion = $state('full');
  let override = $state(true);
  let busy = $state(false);
  let error = $state('');
  let notice = $state('');
  let loaded = $state(false);
  let importInput: HTMLInputElement;
  const all = $derived([...builtins,...(draft?.custom ?? [])]);
  let custom = $derived(draft?.custom.find(t => t.id === selected));
  const current = $derived(all.find(t => t.id === selected) ?? sourceLab);

  $effect(() => {
    if (authState.status === 'anonymous') void goto('/sign-in',{replaceState:true});
    if (authState.isAdmin && !loaded) { loaded = true; void load(); }
  });

  async function load() {
    busy = true;
    error = notice = '';
    try {
      const config = await fetchInstanceConfiguration();
      const get = (key: string) => config.settings.find(s => s.key === 'instance.'+key)?.value;
      draft = catalogSchema.parse(JSON.parse(String(get('themes'))));
      revision = config.revision;
      selected = draft.default;
      scheme = String(get('color_scheme'));
      motion = String(get('motion'));
      override = get('motion_override') === true;
    } catch { error = 'Could not load theme configuration.'; }
    finally { busy = false; }
  }

  function add(base: Theme, name: string) {
    if (!draft || draft.custom.length >= 32) { error = 'The instance supports 32 custom themes.'; return; }
    const id = 'custom-'+Array.from(crypto.getRandomValues(new Uint8Array(12)), byte => byte.toString(16).padStart(2,'0')).join('');
    draft.custom.push(themeSchema.parse({...base,id,name:name.slice(0,48)}));
    draft.enabled.push(id);
    selected = id;
    notice = error = '';
  }

  function remove() {
    if (!draft || !custom || draft.default === selected || !confirm('Remove this custom theme when you save changes?')) return;
    draft.custom = draft.custom.filter(t => t.id !== selected);
    draft.enabled = draft.enabled.filter(id => id !== selected);
    selected = draft.default;
  }

  async function readFile(input: HTMLInputElement) {
    const file = input.files?.[0];
    input.value = '';
    if (!file) return;
    try {
      if (file.size > 8192) throw new Error();
      const theme = themeSchema.parse(JSON.parse(await file.text()));
      add(theme,theme.name);
    } catch { error = 'Choose a valid SourceLab theme JSON file under 8 KiB.'; }
  }

  function exportFile() {
    const data = themeSchema.safeParse({...current,id:'custom-export'});
    if (!data.success) { error = 'Check the theme name and values before exporting.'; return; }
    const link = document.createElement('a');
    link.href = URL.createObjectURL(new Blob([JSON.stringify(data.data,null,2)], {type:'application/json'}));
    link.download = data.data.name+'.json';
    link.click();
    URL.revokeObjectURL(link.href);
  }

  async function save() {
    if (!draft || busy) return;
    notice = error = '';
    const parsed = catalogSchema.safeParse(draft);
    if (!parsed.success) { error = 'Use a name of 1–48 letters, numbers, spaces, dots, underscores, parentheses or hyphens.'; return; }
    busy = true;
    try {
      const result = await updateInstanceConfiguration(revision,{
        'instance.themes': JSON.stringify(parsed.data), 'instance.motion': motion,
        'instance.motion_override':override, 'instance.color_scheme':scheme,
      });
      revision = result.revision;
      await refreshInstanceInfo();
      notice = 'Appearance saved.';
    } catch (cause) { error = cause instanceof Error ? cause.message : 'Unable to save appearance.'; }
    finally { busy = false; }
  }
</script>

<svelte:head><title>Themes · Instance administration</title></svelte:head>
<section>
  <header><div><small>Appearance</small><h1>Themes</h1></div>
    {#if authState.isAdmin}
      <button type="button" disabled={busy} onclick={load}>Reload</button>
      <button type="button" class="primary" disabled={!draft || busy} onclick={save}>Save changes</button>
    {/if}
  </header>
  {#if error}<p role="alert">{error}</p>{/if}
  {#if notice}<p role="status">{notice}</p>{/if}
  {#if authState.isAuthenticated && !authState.isAdmin}<p>Administrator access required.</p>
  {:else if draft && authState.isAdmin}
    <fieldset disabled={busy}>
      <div class="policy">
        <label>Default theme<select bind:value={draft.default}>
          {#each all as theme (theme.id)}{#if draft.enabled.includes(theme.id)}<option value={theme.id}>{theme.name}</option>{/if}{/each}
        </select></label>
        <label>Default color scheme<select bind:value={scheme}>
          <option value="system">System</option><option value="light">Light</option><option value="dark">Dark</option>
        </select></label>
        <label class="check"><input type="checkbox" bind:checked={draft.enforced}/> Enforce theme and color scheme</label>
        <label>Default animations<select bind:value={motion}>
          <option value="full">Full animations</option><option value="reduced">Reduced animations</option><option value="disabled">Disabled instance-wide</option>
        </select></label>
        <label class="check"><input type="checkbox" disabled={motion === 'disabled'} bind:checked={override}/> Allow personal animation preferences</label>
      </div>
      <div class="library">
        <aside>
          <h2>Theme library</h2>
          {#each all as item (item.id)}
            <div class="row" class:active={selected === item.id}>
              <button type="button" aria-pressed={selected === item.id} onclick={() => selected = item.id}>
                <i style:background={item.dark.canvas} style:border-color={item.dark.brand}></i>{item.name || 'Untitled'}
              </button>
              <input type="checkbox" aria-label={'Enable '+item.name} value={item.id} disabled={draft.default === item.id} bind:group={draft.enabled}/>
            </div>
          {/each}
          <div class="tools">
            <button type="button" onclick={() => add(sourceLab,'New theme')}>New theme</button>
            <button type="button" onclick={() => importInput.click()}>Import JSON</button>
            <input hidden bind:this={importInput} type="file" accept=".json,application/json" onchange={event => readFile(event.currentTarget)} />
          </div>
        </aside>
        <div class="detail">
          <div class="tools">
            <h2>{custom ? 'Custom theme' : 'Built-in theme'}</h2>
            <button type="button" onclick={() => add(current,current.name+' copy')}>Duplicate</button>
            <button type="button" onclick={exportFile}>Export</button>
            {#if custom}<button type="button" disabled={draft.default===selected} onclick={remove}>Delete</button>{/if}
          </div>
          <ThemePreview theme={current}/>
          {#if custom}
            {#key custom.id}<ThemeEditor bind:theme={custom}/>{/key}
          {:else}<p>Duplicate this built-in theme to customize it.</p>{/if}
        </div>
      </div>
    </fieldset>
  {:else if busy}<p role="status">Loading themes…</p>{/if}
</section>
<style>
  section { max-width: 1400px; margin:auto; padding:var(--space-6) 0; font:var(--type-body) var(--font-ui); }
  header,.tools,.row,button,.check { display:flex; align-items:center; gap:var(--space-2); }
  header,.tools { flex-wrap:wrap; }
  header div,h2 { margin-right:auto; }
  h1 { margin:0; font-size:2rem; }
  h2 { font-size:1rem; }
  small { color:var(--color-signal-1); font:var(--type-caption) var(--font-mono); text-transform:uppercase; }
  fieldset { margin:0; border:none; padding:0; min-width:0; }
  .policy,.library,.detail,label { display:grid; align-items:start; gap:var(--space-4); min-width:0; }
  .policy { grid-template-columns:repeat(auto-fit,minmax(min(196px,100%),1fr)); align-items:center; border-block:var(--border-width) solid var(--color-line-1); padding:var(--space-5) 0; margin-block:var(--space-5); }
  label { gap:var(--space-2); font-weight:600; }
  .library { grid-template-columns:minmax(200px,22%) minmax(0,1fr); gap:var(--space-8); }
  input { max-width:100%; }
  button { padding:var(--space-2) var(--space-3); border:var(--border-width) solid var(--color-line-2); border-radius:var(--radius-control); background:var(--color-surface-1); color:var(--color-ink-1); overflow-wrap:anywhere; }
  .primary:hover { background:var(--color-signal-1); }
  .primary { background:var(--color-ink-1); color:var(--color-canvas); }
  button:disabled { opacity:.6; }
  .row { padding-right:var(--space-2); border-radius:var(--radius-control); }
  .row button { flex:1; border:none; background:transparent; min-width:0; text-align:left; }
  .row:hover,button:not(.primary):hover { color:var(--color-signal-1); }
  .active { background:var(--color-surface-selected); }
  i { flex:none; width:22px; height:22px; border:4px solid; border-radius:50%; }
  aside > .tools { margin-top:var(--space-4); }
  [role='alert'] { color:var(--color-status-error); }
  .detail, aside { min-width: 0; }
  @media(max-width:980px) { .library { grid-template-columns:minmax(0,1fr); } }
</style>
