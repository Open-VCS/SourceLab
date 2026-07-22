<script lang="ts">
  // biome-ignore lint/correctness/noUnusedVariables: Svelte template usage is not visible to Biome.
  const treeEntries = [
    { path: 'lore.toml', type: 'file' },
    { path: 'chapters', type: 'directory' },
    { path: 'chapters/01-origin.md', type: 'file' },
    { path: 'notes', type: 'directory' },
  ] as const;

  // biome-ignore lint/correctness/noUnusedVariables: Svelte template usage is not visible to Biome.
  const productFacts = [
    { label: 'Repository model', value: 'Lore-first' },
    { label: 'Deployment', value: 'Hosted or self-managed' },
    { label: 'Preview state', value: 'Illustrative only' },
  ] as const;
</script>

<svelte:head>
  <title>SourceLab — a forge for Lore repositories</title>
  <meta name="description" content="SourceLab is an alternative GitHub-style forge for creating, hosting, and browsing Lore repositories." />
</svelte:head>

<div class="landing">
  <section class="hero" aria-labelledby="page-title">
    <div class="hero__copy">
      <p class="eyebrow">Lore repository forge</p>
      <h1 id="page-title">A forge for Lore repositories.</h1>
      <p class="hero__lede">SourceLab is an alternative GitHub-style home for Lore repositories, with the repository record kept close to its documentation and structure.</p>
      <a class="button button--primary" href="#repository-preview">View the repository preview <span aria-hidden="true">↓</span></a>
      <p class="hero__note">SourceLab is under active development. Account actions and repository navigation are not available from this page.</p>
    </div>
    <aside class="hero__aside" aria-label="SourceLab product facts">
      <p class="aside-label"><span aria-hidden="true">●</span> Product facts</p>
      <p class="aside-rule" aria-hidden="true"></p>
      <p class="aside-quote">A practical reading surface for repositories with context.</p>
      <dl class="aside-meta">
        {#each productFacts as fact}<div><dt>{fact.label}</dt><dd>{fact.value}</dd></div>{/each}
      </dl>
    </aside>
  </section>

  <section id="repository-preview" class="repository-section" aria-labelledby="repository-title">
    <div class="section-intro">
      <p class="eyebrow">Illustrative sample · field notes</p>
      <h2 id="repository-title">A neutral repository surface.</h2>
      <p>This sample is static fixture data for showing the reading order. It is not a real third-party or SourceLab repository, and navigation is unavailable.</p>
    </div>
    <article class="repository" aria-label="Illustrative sample repository preview">
      <header class="repository__header">
        <div><p class="repository__owner">sample /</p><h3>field-notes</h3></div>
        <span class="tag">Illustrative sample</span>
      </header>
      <p class="repository__description">A small Lore repository for notes, chapters, and working context.</p>
      <div class="repository__facts" aria-label="Sample repository details">
        <span><b>main</b> branch</span><span><b>preview-001</b> revision</span><span><b>Static</b> state</span>
      </div>
      <div class="repository__path"><span aria-hidden="true">⌂</span><code>sample / field-notes</code><span class="path-muted">/</span></div>
      <div class="tree" aria-label="Illustrative sample repository tree">
        {#each treeEntries as entry}<div class="tree__row"><span class="tree__icon" aria-hidden="true">{entry.type === 'directory' ? '▾' : '·'}</span><code>{entry.path}</code><span class="tree__type">{entry.type}</span></div>{/each}
      </div>
      <div class="readme"><p class="readme__label">README excerpt</p><p>Field notes for a Lore collection. Start with the chapters, then follow the links in the record.</p></div>
      <div class="repository__unavailable"><span>Preview only: repository navigation is unavailable.</span><span class="unavailable-control" aria-hidden="true">No live actions</span></div>
    </article>
  </section>

  <section class="values" aria-labelledby="values-title">
    <div class="section-intro section-intro--wide"><p class="eyebrow">The SourceLab approach</p><h2 id="values-title">Keep the repository record in view.</h2></div>
    <div class="value-grid">
      <article class="value"><div class="value__top"><span class="value__icon" aria-hidden="true">⌁</span><span class="value__index">01</span></div><h3>Read the whole record</h3><p>Identity, tree, revisions, and documentation belong in one practical view.</p></article>
      <article class="value"><div class="value__top"><span class="value__icon" aria-hidden="true">⌘</span><span class="value__index">02</span></div><h3>Built for Lore</h3><p>The forge surface follows the structure of Lore repositories rather than assuming a generic project shape.</p></article>
      <article class="value"><div class="value__top"><span class="value__icon" aria-hidden="true">◇</span><span class="value__index">03</span></div><h3>Deploy with intent</h3><p>Hosted and self-managed deployment are product directions, not claims about unavailable homepage actions.</p></article>
    </div>
  </section>
</div>

<style>
  .landing { width: min(var(--layout-wide, 1280px), calc(100% - var(--space-6) * 2)); margin: 0 auto; }
  .hero { display: grid; grid-template-columns: minmax(0, 1.4fr) minmax(280px, 0.6fr); gap: var(--space-16); align-items: end; padding: var(--space-20) 0 var(--space-16); border-bottom: 1px solid var(--color-line-1); }
  .eyebrow { margin: 0 0 var(--space-5); color: var(--color-signal-1); font: var(--type-overline) var(--font-mono); letter-spacing: .12em; text-transform: uppercase; }
  h1, h2, h3, p { margin-top: 0; } h1 { max-width: 760px; margin-bottom: var(--space-6); font: 650 var(--type-display) var(--font-ui); letter-spacing: -.065em; } h2 { margin-bottom: var(--space-4); font: 650 var(--type-heading) var(--font-ui); letter-spacing: -.035em; } h3 { margin-bottom: var(--space-3); font: 600 var(--type-subheading) var(--font-ui); }
  .hero__lede { max-width: 680px; margin-bottom: var(--space-8); color: var(--color-ink-2); font: var(--type-body-lg) var(--font-ui); }
  .button { display: inline-flex; align-items: center; justify-content: center; min-height: 40px; padding: var(--space-2) var(--space-4); border: 1px solid var(--color-signal-1); border-radius: var(--radius-control); color: var(--color-canvas); background: var(--color-signal-1); text-decoration: none; font: 600 var(--type-body) var(--font-ui); transition: border-color 120ms ease-out, color 120ms ease-out, background-color 120ms ease-out; } .button span { padding-left: var(--space-2); } .button:hover { border-color: var(--color-signal-2); background: var(--color-signal-2); } .hero__note { max-width: 520px; margin: var(--space-4) 0 0; color: var(--color-ink-3); font: var(--type-caption) var(--font-ui); }
  .hero__aside { align-self: center; padding-left: var(--space-8); border-left: 1px solid var(--color-line-2); } .aside-label { display: flex; gap: var(--space-2); color: var(--color-ink-3); font: var(--type-overline) var(--font-mono); letter-spacing: .08em; text-transform: uppercase; } .aside-label span { color: var(--color-signal-1); } .aside-rule { margin: var(--space-8) 0; border-top: 1px solid var(--color-line-1); } .aside-quote { max-width: 300px; margin-bottom: var(--space-8); color: var(--color-ink-1); font: var(--type-subheading) var(--font-ui); } .aside-meta { display: grid; gap: var(--space-3); margin: 0; color: var(--color-ink-3); font: var(--type-code) var(--font-mono); } .aside-meta div { display: flex; justify-content: space-between; gap: var(--space-3); } .aside-meta dd { margin: 0; color: var(--color-ink-2); }
  .repository-section, .values { padding: var(--space-20) 0; border-bottom: 1px solid var(--color-line-1); } .repository-section { display: grid; grid-template-columns: minmax(240px, .75fr) minmax(0, 1.25fr); gap: var(--space-12); align-items: start; } .section-intro { max-width: 400px; } .section-intro p:last-child { color: var(--color-ink-2); font: var(--type-body) var(--font-ui); } .section-intro--wide { max-width: 560px; margin-bottom: var(--space-10); }
  .repository { overflow: hidden; border: 1px solid var(--color-line-2); border-radius: var(--radius-panel); background: var(--color-surface-1); } .repository__header, .repository__description, .repository__facts, .repository__path, .tree, .readme, .repository__unavailable { margin-right: var(--space-6); margin-left: var(--space-6); } .repository__header { display: flex; align-items: start; justify-content: space-between; gap: var(--space-4); padding: var(--space-6) 0 var(--space-4); } .repository__owner { margin-bottom: var(--space-1); color: var(--color-ink-3); font: var(--type-code) var(--font-mono); } .repository__header h3 { margin: 0; color: var(--color-ink-1); font: 650 var(--type-title) var(--font-ui); } .tag { padding: var(--space-1) var(--space-2); border: 1px solid var(--color-line-2); border-radius: var(--radius-pill); color: var(--color-signal-1); font: var(--type-caption) var(--font-mono); white-space: nowrap; } .repository__description { margin-bottom: var(--space-5); color: var(--color-ink-2); font: var(--type-body) var(--font-ui); }
  .repository__facts { display: flex; flex-wrap: wrap; gap: var(--space-4); padding: var(--space-4) 0; border-top: 1px solid var(--color-line-1); border-bottom: 1px solid var(--color-line-1); color: var(--color-ink-3); font: var(--type-caption) var(--font-mono); } .repository__facts b { color: var(--color-ink-1); font-weight: 500; } .repository__path { display: flex; gap: var(--space-2); align-items: center; padding: var(--space-4) 0 var(--space-2); color: var(--color-signal-1); } .repository__path code, .path-muted { font: var(--type-code) var(--font-mono); } .path-muted { color: var(--color-ink-3); }
  .tree__row { display: grid; grid-template-columns: var(--space-6) minmax(0, 1fr) auto; align-items: center; min-height: 40px; border-bottom: 1px solid var(--color-line-1); color: var(--color-ink-2); } .tree__icon { color: var(--color-signal-1); font: var(--type-body) var(--font-mono); } .tree code { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font: var(--type-code) var(--font-mono); } .tree__type { color: var(--color-ink-3); font: var(--type-caption) var(--font-mono); } .readme { padding: var(--space-5) 0 var(--space-2); } .readme__label { margin-bottom: var(--space-2); color: var(--color-ink-3); font: var(--type-overline) var(--font-mono); text-transform: uppercase; } .readme p:last-child { margin-bottom: 0; color: var(--color-ink-2); font: var(--type-body) var(--font-ui); } .repository__unavailable { display: flex; align-items: center; justify-content: space-between; gap: var(--space-4); margin-bottom: var(--space-5); color: var(--color-ink-3); font: var(--type-caption) var(--font-ui); } .unavailable-control { min-height: 40px; padding: var(--space-2) var(--space-3); border: 1px solid var(--color-line-1); border-radius: var(--radius-control); color: var(--color-ink-disabled); background: var(--color-surface-2); }
  .value-grid { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); border-top: 1px solid var(--color-line-1); } .value { min-height: 220px; padding: var(--space-6) var(--space-6) 0 0; border-right: 1px solid var(--color-line-1); } .value + .value { padding-left: var(--space-6); } .value:last-child { border-right: 0; } .value__top { display: flex; justify-content: space-between; margin-bottom: var(--space-10); color: var(--color-signal-1); font: var(--type-code) var(--font-mono); } .value__icon { font-size: var(--type-heading); } .value__index { color: var(--color-ink-3); } .value p { margin-bottom: 0; color: var(--color-ink-2); font: var(--type-body) var(--font-ui); }
  a:focus-visible { outline: 2px solid var(--color-signal-1); outline-offset: var(--space-1); } @media (max-width: 900px) { .hero { grid-template-columns: 1fr; gap: var(--space-12); } .hero__aside { align-self: start; padding: var(--space-6) 0 0; border-top: 1px solid var(--color-line-2); border-left: 0; } .repository-section { grid-template-columns: 1fr; gap: var(--space-10); } } @media (max-width: 768px) { .value-grid { grid-template-columns: 1fr; } .value, .value + .value { min-height: 0; padding: var(--space-6) 0; border-right: 0; border-bottom: 1px solid var(--color-line-1); } .value:last-child { border-bottom: 0; } } @media (max-width: 640px) { .landing { width: calc(100% - var(--space-6) * 2); } .hero, .repository-section, .values { padding: var(--space-12) 0; } h1 { font-size: 40px; } .button { width: 100%; } .repository__header, .repository__description, .repository__facts, .repository__path, .tree, .readme, .repository__unavailable { margin-right: var(--space-4); margin-left: var(--space-4); } .repository__unavailable { align-items: stretch; flex-direction: column; } } @media (prefers-reduced-motion: reduce) { .button { transition: none; } }
</style>
