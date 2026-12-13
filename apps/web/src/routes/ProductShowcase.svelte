<script lang="ts">
  import ForgeStack from "$lib/components/ForgeStack.svelte";
  import Icon from "$lib/components/Icon.svelte";
  import { instanceInfo } from '$lib/instance-info.svelte';
</script>
<div class="landing">
  <section class="hero">
    <div class="hero__content">
      <p class="kicker"><i></i> A Lore-first forge</p>
      <h1>Code together. <br/>Own the forge<span>.</span></h1>
      <p class="lede"><strong>{instanceInfo.name}</strong> brings Lore repositories, code review, and issue tracking together in one self-hosted workspace.</p>
      <div class="actions">
        <a href="/explore">Explore repositories <Icon name="arrow-right"/></a>
        {#if instanceInfo.allowPublicRegistration}
          <a href="/register">Create your account</a>
        {:else}
          <a href="/sign-in">Sign in</a>
        {/if}
      </div>
    </div>
    <ForgeStack/>
  </section>
  <section class="capability-band" aria-label="Features">
    <article>
      <Icon name="branch"/>
      <h2>Native to Lore</h2>
      <p>Clone and push with the Lore client. Browse files, branches, and revision history on the web.</p>
    </article>
    <article>
      <Icon name="commit"/>
      <h2>Review in context</h2>
      <p>Compare changes side by side, leave comments on the diff, and track work through issues.</p>
    </article>
    <article>
      <Icon name="settings"/>
      <h2>Self-hosted by design</h2>
      <p>Run the web interface and Lore server together. Manage users, teams, and repository access.</p>
    </article>
  </section>
</div>

<style>
  .landing { width: min(var(--layout-forge), 100% - 48px); margin: auto; }
  .hero { display: grid; grid-template-columns: 1fr 1.05fr; align-items: center; padding: clamp(34px,5vw,92px) 0; }
  .hero__content { padding-left: 2%; }
  p,h1,h2 { margin: 0; }
  .kicker { display: flex; align-items: center; gap: 12px; font: 600 12px var(--font-mono); text-transform: uppercase; letter-spacing: .11em; }
  i { width: 32px; height: 14px; transform: skew(-28deg); background: repeating-linear-gradient(90deg,var(--brand) 0 4px, transparent 4px 7px); }
  h1 { margin: 26px 0; font: 800 clamp(42px,5.85vw,82px)/1.07 var(--font-ui); letter-spacing: -.062em; }
  span { color: var(--brand); }
  .lede { overflow-wrap: anywhere; max-width: 465px; font: 500 clamp(16px,1.32vw,19px)/1.65 var(--font-ui); color: var(--color-ink-2); }
  .actions { display: flex; gap: 12px; margin-top: 36px; flex-wrap: wrap; }
  a { display: inline-flex; align-items: center; justify-content: center; gap: 16px; padding: 0 20px; min-height: 50px; border-radius: var(--radius-control); border: var(--border-width) solid var(--color-line-2); font: 700 var(--type-body) var(--font-ui); text-decoration: none; }
  a:first-child { color: var(--brand-ink); background: var(--brand); border-color: transparent; }
  a:hover { background: var(--color-ink-1); color: var(--color-canvas); }
  .capability-band { display: grid; grid-template-columns: repeat(3,1fr); padding: 44px 0; border-top: var(--border-width) solid var(--color-line-2); }
  article { padding: 0 10%; }
  article:first-child { padding-left: 3%; }
  article + article { border-left: var(--border-width) solid var(--color-line-1); }
  article :global(svg.icon) { width: 26px; height: 26px; color: var(--color-signal-1); }
  h2 { font-size: 21px; margin: 16px 0 10px; }
  article p { color: var(--color-ink-2); font: var(--type-body) var(--font-ui); }
  @media (max-width: 840px) {
    .hero, .capability-band { grid-template-columns: 1fr; }
    .hero { padding: 52px 0 16px; gap: 24px; }
    .hero__content { padding: 0; }
    h1 { font-size: clamp(37px,11vw,70px); margin: 20px 0; }
    .hero > :global(svg) { max-width: 480px; margin: auto; }
    .capability-band { padding: 0; }
    .capability-band article { padding: 24px 0; border: none; border-bottom: var(--border-width) solid var(--color-line-1); }
    .actions { margin-top: 24px; }
    a { flex: 1 0 auto; padding: 0 12px; gap: 6px; font-size: 13px; }
  }
</style>
