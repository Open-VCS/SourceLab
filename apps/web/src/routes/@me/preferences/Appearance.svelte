<script lang="ts">
  import SettingsPanel from '$lib/components/SettingsPanel.svelte';
  import { appearancePolicy } from '$lib/appearance.svelte';
  import { authState, updateSignedInUser } from '$lib/auth.svelte';
  import { saveAppearance, type Appearance } from '$lib/api/auth';

  const policy = $derived(appearancePolicy());
  let theme = $derived(policy.theme);
  let scheme = $derived<Appearance['scheme']>(policy.scheme);
  let motion = $derived<Appearance['motion']>(policy.movement);
  let busy = $state(false);
  let message = $state('');
  let errorMessage = $state('');

  function clearFeedback() {
    message = '';
    errorMessage = '';
  }

  async function save(event: SubmitEvent) {
    event.preventDefault();
    const user = authState.user;
    if (!user || busy) return;
    busy = true;
    clearFeedback();
    try {
      const appearance = await saveAppearance({theme,scheme,motion});
      updateSignedInUser({...user,appearance});
      message = 'Appearance saved for your account.';
    } catch (error) {
      errorMessage = error instanceof Error ? error.message : 'Unable to save appearance.';
    } finally { busy = false; }
  }
</script>
<SettingsPanel id="appearance" heading="appearance-title" title="Appearance" description="Your preferences follow your account across devices.">
  <form onsubmit={save} onchange={clearFeedback}>
    {#if policy.personal}
      <label for="design">Theme</label>
      <select id="design" bind:value={theme} disabled={busy}>
        <option value="">Instance default</option>
        {#each policy.allowed as item (item.id)}<option value={item.id}>{item.name}</option>{/each}
      </select>
      <label for="scheme">Color scheme</label>
      <select id="scheme" bind:value={scheme} disabled={busy}>
        <option value="">Instance default</option><option value="system">System</option><option value="light">Light</option><option value="dark">Dark</option>
      </select>
    {:else}<p>{policy.active.name} · Set by administrator</p>{/if}
    {#if policy.animated}
      <label for="motion">Animations</label>
      <select id="motion" bind:value={motion} disabled={busy}>
        <option value="">Instance default ({policy.motion.level})</option>
        <option value="full">Full animations</option><option value="reduced">Reduced animations</option><option value="disabled">Disabled animations</option>
      </select>
      <p>System reduced motion takes precedence.</p>
    {:else}<p>Animations set to {policy.motion.level} by administrator.</p>{/if}
    {#if policy.personal || policy.animated}
      <button type="submit" aria-disabled={busy || undefined}>{busy ? 'Saving appearance…' : 'Save appearance'}</button>
    {/if}
    {#if errorMessage}<p role="alert">{errorMessage}</p>
    {:else if message}<p role="status">{message}</p>{/if}
  </form>
</SettingsPanel>

<style>
  button[aria-disabled='true'] { opacity: .65; cursor: wait; }
</style>
