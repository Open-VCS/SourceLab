<script lang="ts">
  // biome-ignore lint/correctness/noUnusedImports: Svelte template usage is not visible to Biome.
  import { resolve } from '$app/paths';
  import { showcaseRepositories } from '$lib/repositories/showcase';

  // biome-ignore lint/correctness/noUnusedVariables: Svelte template usage is not visible to Biome.
  const featuredRepository = showcaseRepositories.find(({ routeTarget }) => routeTarget !== null);
  // biome-ignore lint/correctness/noUnusedVariables: Svelte template usage is not visible to Biome.
  const valueGroups = [
    { icon: '⌁', title: 'Read the whole record', text: 'Repository identity, tree, revisions, and documentation stay in one practical view.' },
    { icon: '⌘', title: 'Work where teams can follow', text: 'Hosted or self-managed, with a calmer path from source discovery to shared context.' },
    { icon: '◇', title: 'Built around Lore', text: 'A single SourceLab application keeps the forge surface close to the repository model.' },
  ] as const;
</script>

<svelte:head>
  <title>SourceLab — source work, with context</title>
  <meta name="description" content="SourceLab is a hosted and self-managed home for creating, browsing, and collaborating on Lore repositories." />
</svelte:head>

<div class="landing">
  <section class="hero" aria-labelledby="page-title">
    <div class="hero__copy">
      <p class="eyebrow">Lore repository forge</p>
      <h1 id="page-title">A focused forge for source with context.</h1>
      <p class="hero__lede">SourceLab brings repositories, documentation, and collaboration into one understandable workspace — hosted when you want it, self-managed when you need it.</p>
      <div class="hero__actions" aria-label="Account actions">
        <a class="button button--primary" href={resolve('/register')}>Create an account <span aria-hidden="true">→</span></a>
        <a class="button button--secondary" href={resolve('/sign-in')}>Sign in</a>
      </div>
      <p class="hero__note">Account creation and sign-in are coming online with the next workspace milestone.</p>
    </div>
    <aside class="hero__aside" aria-label="SourceLab principles">
      <p class="aside-label"><span aria-hidden="true">●</span> Repository depth</p>
      <p class="aside-rule" aria-hidden="true"></p>
      <p class="aside-quote">Find the source. Understand its shape. Keep the work moving.</p>
      <dl class="aside-meta"><div><dt>Model</dt><dd>Lore-first</dd></div><div><dt>Deployment</dt><dd>Hosted + self-managed</dd></div></dl>
    </aside>
  </section>

  {#if featuredRepository}
    <section class="repository-section" aria-labelledby="repository-title">
      <div class="section-intro">
        <p class="eyebrow">Sample repository · typed showcase data</p>
        <h2 id="repository-title">See the useful parts first.</h2>
        <p>A dense preview of the SourceLab reading order. It is representative data, not a live repository, and its navigation is unavailable.</p>
      </div>
      <article class="repository" aria-label="Sample repository preview">
        <header class="repository__header">
          <div><p class="repository__owner">{featuredRepository.owner} /</p><h3>{featuredRepository.name}</h3></div>
          <span class="tag">Sample · public</span>
        </header>
        <p class="repository__description">{featuredRepository.description}</p>
        <div class="repository__tabs" aria-label="Unavailable repository sections"><span class="tab tab--active">Code</span><span class="tab tab--disabled">Issues unavailable</span><span class="tab tab--disabled">Reviews unavailable</span></div>
        <div class="repository__facts" aria-label="Sample repository details"><span><b>{featuredRepository.language}</b> language</span><span><b>{featuredRepository.defaultBranch}</b> branch</span><span><b>{featuredRepository.latestRevision.shortId}</b> revision</span></div>
        <div class="repository__path"><span aria-hidden="true">⌂</span><code>/</code><span class="path-muted">main</span></div>
        <div class="tree" aria-label="Sample repository tree">
          {#each featuredRepository.treeEntries as entry}
            <div class="tree__row"><span class="tree__icon" aria-hidden="true">{entry.type === 'directory' ? '▾' : '·'}</span><code>{entry.path}</code><span class="tree__type">{entry.type}</span></div>
          {/each}
        </div>
        <div class="commit"><span class="commit__marker" aria-hidden="true"></span><span>{featuredRepository.latestRevision.message}</span><code>{featuredRepository.latestRevision.shortId}</code></div>
        <div class="repository__unavailable"><span>Preview only: repository navigation is unavailable.</span><button type="button" disabled>Open repository</button></div>
      </article>
    </section>
  {/if}

  <section class="values" aria-labelledby="values-title">
    <div class="section-intro section-intro--wide"><p class="eyebrow">The SourceLab point of view</p><h2 id="values-title">Less ceremony between you and the source.</h2></div>
    <div class="value-grid">
      {#each valueGroups as group, index}
        <article class="value"><div class="value__top"><span class="value__icon" aria-hidden="true">{group.icon}</span><span class="value__index">0{index + 1}</span></div><h3>{group.title}</h3><p>{group.text}</p></article>
      {/each}
    </div>
  </section>

  <section class="closing" aria-labelledby="closing-title"><div><p class="eyebrow">Start with the source</p><h2 id="closing-title">Make the repository the clearest place to begin.</h2></div><a class="text-link" href={resolve('/explore')}>Browse sample repositories <span aria-hidden="true">→</span></a></section>
</div>

<style>
  .landing { width: min(var(--layout-wide, 1280px), calc(100% - var(--space-6) * 2)); margin: 0 auto; }
  .hero { display: grid; grid-template-columns: minmax(0, 1.4fr) minmax(280px, 0.6fr); gap: var(--space-16); align-items: end; padding: var(--space-20) 0 var(--space-16); border-bottom: 1px solid var(--color-line-1); }
  .eyebrow { margin: 0 0 var(--space-5); color: var(--color-signal-1); font: var(--type-overline) var(--font-mono); letter-spacing: .12em; text-transform: uppercase; }
  h1, h2, h3, p { margin-top: 0; } h1 { max-width: 760px; margin-bottom: var(--space-6); font: 650 var(--type-display) var(--font-ui); letter-spacing: -.065em; } h2 { margin-bottom: var(--space-4); font: 650 var(--type-heading) var(--font-ui); letter-spacing: -.035em; } h3 { margin-bottom: var(--space-3); font: 600 var(--type-subheading) var(--font-ui); }
  .hero__lede { max-width: 680px; margin-bottom: var(--space-8); color: var(--color-ink-2); font: var(--type-body-lg) var(--font-ui); }
  .hero__actions { display: flex; flex-wrap: wrap; gap: var(--space-3); } .button { display: inline-flex; align-items: center; justify-content: center; min-height: 44px; padding: var(--space-3) var(--space-4); border: 1px solid var(--color-line-2); border-radius: var(--radius-control); text-decoration: none; font: 600 var(--type-body) var(--font-ui); transition: border-color 120ms ease-out, color 120ms ease-out, background-color 120ms ease-out; } .button--primary { border-color: var(--color-signal-1); color: var(--color-canvas); background: var(--color-signal-1); } .button--primary span { padding-left: var(--space-2); } .button--secondary { color: var(--color-ink-1); } .button:hover { border-color: var(--color-signal-2); } .button--primary:hover { color: var(--color-canvas); background: var(--color-signal-2); } .button--secondary:hover { color: var(--color-signal-2); background: var(--color-surface-selected); } .hero__note { max-width: 420px; margin: var(--space-4) 0 0; color: var(--color-ink-3); font: var(--type-caption) var(--font-ui); }
  .hero__aside { align-self: center; padding-left: var(--space-8); border-left: 1px solid var(--color-line-2); } .aside-label { display: flex; gap: var(--space-2); color: var(--color-ink-3); font: var(--type-overline) var(--font-mono); letter-spacing: .08em; text-transform: uppercase; } .aside-label span, .commit__marker { color: var(--color-signal-1); } .aside-rule { margin: var(--space-8) 0; border-top: 1px solid var(--color-line-1); } .aside-quote { max-width: 300px; margin-bottom: var(--space-8); color: var(--color-ink-1); font: var(--type-subheading) var(--font-ui); } .aside-meta { display: grid; gap: var(--space-3); margin: 0; color: var(--color-ink-3); font: var(--type-code) var(--font-mono); } .aside-meta div { display: flex; justify-content: space-between; gap: var(--space-3); } .aside-meta dt { color: var(--color-ink-3); } .aside-meta dd { margin: 0; color: var(--color-ink-2); }
  .repository-section, .values { padding: var(--space-20) 0; border-bottom: 1px solid var(--color-line-1); } .repository-section { display: grid; grid-template-columns: minmax(240px, .75fr) minmax(0, 1.25fr); gap: var(--space-12); align-items: start; } .section-intro { max-width: 400px; } .section-intro p:last-child { color: var(--color-ink-2); font: var(--type-body) var(--font-ui); } .section-intro--wide { max-width: 560px; margin-bottom: var(--space-10); }
  .repository { overflow: hidden; border: 1px solid var(--color-line-2); border-radius: var(--radius-panel); background: var(--color-surface-1); } .repository__header, .repository__description, .repository__tabs, .repository__facts, .repository__path, .tree, .commit, .repository__unavailable { margin-right: var(--space-6); margin-left: var(--space-6); } .repository__header { display: flex; align-items: start; justify-content: space-between; gap: var(--space-4); padding: var(--space-6) 0 var(--space-4); } .repository__owner { margin-bottom: var(--space-1); color: var(--color-ink-3); font: var(--type-code) var(--font-mono); } .repository__header h3 { margin: 0; color: var(--color-ink-1); font: 650 var(--type-title) var(--font-ui); } .tag { padding: var(--space-1) var(--space-2); border: 1px solid var(--color-line-2); border-radius: var(--radius-pill); color: var(--color-signal-1); font: var(--type-caption) var(--font-mono); white-space: nowrap; } .repository__description { margin-bottom: var(--space-5); color: var(--color-ink-2); font: var(--type-body) var(--font-ui); }
  .repository__tabs { display: flex; gap: var(--space-5); border-bottom: 1px solid var(--color-line-1); font: var(--type-meta) var(--font-ui); } .tab { min-height: 40px; padding-top: var(--space-3); } .tab--active { border-bottom: 2px solid var(--color-signal-1); color: var(--color-ink-1); } .tab--disabled { color: var(--color-ink-disabled); } .repository__facts { display: flex; flex-wrap: wrap; gap: var(--space-4); padding: var(--space-4) 0; border-bottom: 1px solid var(--color-line-1); color: var(--color-ink-3); font: var(--type-caption) var(--font-mono); } .repository__facts b { color: var(--color-ink-1); font-weight: 500; } .repository__path { display: flex; gap: var(--space-2); align-items: center; padding: var(--space-4) 0 var(--space-2); color: var(--color-signal-1); } .repository__path code, .path-muted { font: var(--type-code) var(--font-mono); } .path-muted { color: var(--color-ink-3); }
  .tree__row { display: grid; grid-template-columns: var(--space-6) minmax(0, 1fr) auto; align-items: center; min-height: 40px; border-bottom: 1px solid var(--color-line-1); color: var(--color-ink-2); } .tree__icon { color: var(--color-signal-1); font: var(--type-body) var(--font-mono); } .tree code { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font: var(--type-code) var(--font-mono); } .tree__type { color: var(--color-ink-3); font: var(--type-caption) var(--font-mono); } .commit { display: flex; align-items: center; gap: var(--space-2); padding: var(--space-4) 0; color: var(--color-ink-2); font: var(--type-meta) var(--font-ui); } .commit__marker { width: var(--space-2); height: var(--space-2); border-radius: var(--radius-pill); background: var(--color-signal-1); } .commit code { margin-left: auto; color: var(--color-ink-3); font: var(--type-code) var(--font-mono); } .repository__unavailable { display: flex; align-items: center; justify-content: space-between; gap: var(--space-4); margin-bottom: var(--space-5); color: var(--color-ink-3); font: var(--type-caption) var(--font-ui); } .repository__unavailable button { min-height: 40px; padding: var(--space-2) var(--space-3); border: 1px solid var(--color-line-1); border-radius: var(--radius-control); color: var(--color-ink-disabled); background: var(--color-surface-2); font: var(--type-caption) var(--font-ui); }
  .value-grid { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); border-top: 1px solid var(--color-line-1); } .value { min-height: 220px; padding: var(--space-6) var(--space-6) 0 0; border-right: 1px solid var(--color-line-1); } .value + .value { padding-left: var(--space-6); } .value:last-child { border-right: 0; } .value__top { display: flex; justify-content: space-between; margin-bottom: var(--space-10); color: var(--color-signal-1); font: var(--type-code) var(--font-mono); } .value__icon { font-size: var(--type-heading); } .value__index { color: var(--color-ink-3); } .value p { margin-bottom: 0; color: var(--color-ink-2); font: var(--type-body) var(--font-ui); }
  .closing { display: flex; align-items: end; justify-content: space-between; gap: var(--space-8); padding: var(--space-20) 0; } .closing h2 { max-width: 620px; margin-bottom: 0; font: 650 var(--type-title) var(--font-ui); } .text-link { color: var(--color-ink-1); font: 600 var(--type-body) var(--font-ui); text-underline-offset: var(--space-1); white-space: nowrap; } .text-link span { padding-left: var(--space-1); color: var(--color-signal-1); } .text-link:hover { color: var(--color-signal-2); }
  a:focus-visible, button:focus-visible { outline: 2px solid var(--color-signal-1); outline-offset: var(--space-1); }
  @media (max-width: 900px) { .hero { grid-template-columns: 1fr; gap: var(--space-12); } .hero__aside { align-self: start; padding: var(--space-6) 0 0; border-top: 1px solid var(--color-line-2); border-left: 0; } .repository-section { grid-template-columns: 1fr; gap: var(--space-10); } }
  @media (max-width: 768px) { .value-grid { grid-template-columns: 1fr; } .value, .value + .value { min-height: 0; padding: var(--space-6) 0; border-right: 0; border-bottom: 1px solid var(--color-line-1); } .value:last-child { border-bottom: 0; } .value__top { margin-bottom: var(--space-6); } }
  @media (max-width: 640px) { .landing { width: calc(100% - var(--space-6) * 2); } .hero, .repository-section, .values { padding: var(--space-12) 0; } h1 { font-size: 40px; } .hero__actions, .button { width: 100%; } .hero__actions { flex-direction: column; } .repository__header, .repository__description, .repository__tabs, .repository__facts, .repository__path, .tree, .commit, .repository__unavailable { margin-right: var(--space-4); margin-left: var(--space-4); } .repository__unavailable { align-items: stretch; flex-direction: column; } .repository__unavailable button { width: 100%; } .closing { align-items: start; flex-direction: column; padding: var(--space-12) 0; } .closing h2 { font: 650 var(--type-heading) var(--font-ui); } }
  @media (prefers-reduced-motion: reduce) { .button { transition: none; } }
</style>
