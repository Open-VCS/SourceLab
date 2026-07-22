<script lang="ts">
  // biome-ignore lint/correctness/noUnusedImports: Svelte template usage is not visible to Biome.
  import { resolve } from '$app/paths';
  import { showcaseRepositories } from '$lib/repositories/showcase';

  // biome-ignore lint/correctness/noUnusedVariables: Svelte template usage is not visible to Biome.
  const featuredRepository = showcaseRepositories.find(({ routeTarget }) => routeTarget !== null);

  // biome-ignore lint/correctness/noUnusedVariables: Svelte template usage is not visible to Biome.
  const featureGroups = [
    {
      title: 'Repository context',
      description: 'Move from a repository name to the source, history, and documentation that explain it.',
      items: ['Browse Lore repositories', 'Read the tree and latest revision', 'Keep project context close'],
    },
    {
      title: 'Collaboration with intent',
      description: 'A focused home for teams that want source work to stay understandable and close to its record.',
      items: ['Hosted or self-managed', 'Public and private workspaces', 'A calm surface for shared work'],
    },
    {
      title: 'A native foundation',
      description: 'SourceLab is being built as one coherent application, with the runtime and forge in the same place.',
      items: ['One deployable application', 'Lore-first repository model', 'Transparent runtime readiness'],
    },
  ] as const;
</script>

<svelte:head>
  <title>SourceLab — source work, with context</title>
  <meta
    name="description"
    content="SourceLab is a hosted and self-managed home for creating, browsing, and collaborating on Lore repositories."
  />
</svelte:head>

<div class="landing">
  <section class="landing__hero" aria-labelledby="page-title">
    <div class="hero-copy">
      <p class="eyebrow">A home for Lore repositories</p>
      <h1 id="page-title">Source work, with the context to move it forward.</h1>
      <p class="hero-copy__lede">
        SourceLab brings repositories, documentation, and collaboration into one focused workspace — hosted when
        you want it, self-managed when you need it.
      </p>
      <div class="hero-actions" aria-label="Account actions">
        <a class="button button--primary" href={resolve('/register')}>Create an account <span aria-hidden="true">→</span></a>
        <a class="button button--secondary" href={resolve('/sign-in')}>Sign in</a>
      </div>
      <p class="hero-note">Account creation and sign-in are coming online with the next workspace milestone.</p>
    </div>

    <div class="hero-aside" aria-label="SourceLab workspace preview">
      <div class="signal-line"><span class="signal-line__dot" aria-hidden="true"></span> Repository depth</div>
      <div class="hero-aside__rule" aria-hidden="true"></div>
      <p class="hero-aside__quote">Find the source. Understand its shape. Keep the work moving.</p>
      <div class="hero-aside__meta">
        <span>Hosted + self-managed</span>
        <span>Lore-first</span>
      </div>
    </div>
  </section>

  {#if featuredRepository}
    <section class="showcase" aria-labelledby="showcase-title">
      <div class="section-intro">
        <p class="eyebrow">A glimpse inside</p>
        <h2 id="showcase-title">A repository surface built for reading.</h2>
        <p>Typed showcase data gives the forge a real shape today. Live repository workflows will follow.</p>
      </div>

      <article class="repository-preview">
        <div class="repository-preview__header">
          <div>
            <p class="repository-preview__owner">{featuredRepository.owner} /</p>
            <h3>{featuredRepository.name}</h3>
          </div>
          <span class="repository-preview__visibility">Public</span>
        </div>
        <p class="repository-preview__description">{featuredRepository.description}</p>
        <div class="repository-preview__facts" aria-label="Repository details">
          <span><b>{featuredRepository.language}</b> language</span>
          <span><b>{featuredRepository.defaultBranch}</b> default branch</span>
          <span><b>{featuredRepository.latestRevision.shortId}</b> latest revision</span>
        </div>
        <div class="repository-preview__tree" aria-label="Repository tree preview">
          {#each featuredRepository.treeEntries as entry}
            <div class="tree-row">
              <span class="tree-row__icon" aria-hidden="true">{entry.type === 'directory' ? '▾' : '·'}</span>
              <code>{entry.path}</code>
              <span class="tree-row__type">{entry.type}</span>
            </div>
          {/each}
        </div>
        <div class="repository-preview__commit">
          <span class="commit-marker" aria-hidden="true"></span>
          <span>{featuredRepository.latestRevision.message}</span>
          <code>{featuredRepository.latestRevision.shortId}</code>
        </div>
        <p class="unavailable-note">Repository navigation is not available yet for this showcase.</p>
      </article>
    </section>
  {/if}

  <section class="features" aria-labelledby="features-title">
    <div class="section-intro section-intro--wide">
      <p class="eyebrow">The SourceLab point of view</p>
      <h2 id="features-title">Less ceremony between you and the source.</h2>
    </div>
    <div class="feature-grid">
      {#each featureGroups as group, index}
        <article class="feature-group">
          <span class="feature-group__index" aria-hidden="true">0{index + 1}</span>
          <h3>{group.title}</h3>
          <p>{group.description}</p>
          <ul>
            {#each group.items as item}
              <li><span aria-hidden="true">+</span>{item}</li>
            {/each}
          </ul>
        </article>
      {/each}
    </div>
  </section>

  <section class="closing" aria-labelledby="closing-title">
    <div>
      <p class="eyebrow">Start with the source</p>
      <h2 id="closing-title">Make the repository the clearest place to begin.</h2>
    </div>
    <a class="text-link" href={resolve('/explore')}>Explore the showcase <span aria-hidden="true">→</span></a>
  </section>
</div>

<style>
  .landing { width: min(var(--layout-wide, 1280px), calc(100% - var(--space-6) * 2)); margin: 0 auto; }
  .landing__hero { display: grid; grid-template-columns: minmax(0, 1.25fr) minmax(260px, 0.75fr); gap: var(--space-20); align-items: end; min-height: 520px; padding: var(--space-20) 0 var(--space-16); border-bottom: 1px solid var(--color-line-1); }
  .eyebrow { margin: 0 0 var(--space-5); color: var(--color-signal-1); font: var(--type-overline) var(--font-mono); letter-spacing: 0.12em; text-transform: uppercase; }
  h1, h2, h3, p { margin-top: 0; }
  h1 { max-width: 760px; margin-bottom: var(--space-6); font: 650 var(--type-display) var(--font-ui); letter-spacing: -0.065em; }
  h2 { margin-bottom: var(--space-4); font: 650 var(--type-heading) var(--font-ui); letter-spacing: -0.035em; }
  h3 { margin-bottom: var(--space-3); font: 600 var(--type-subheading) var(--font-ui); }
  .hero-copy__lede { max-width: 680px; margin-bottom: var(--space-8); color: var(--color-ink-2); font: var(--type-body-lg) var(--font-ui); }
  .hero-actions { display: flex; flex-wrap: wrap; gap: var(--space-3); }
  .button { display: inline-flex; align-items: center; justify-content: center; min-height: 44px; padding: var(--space-3) var(--space-4); border: 1px solid var(--color-line-2); border-radius: var(--radius-control); text-decoration: none; font: 600 var(--type-body) var(--font-ui); transition: border-color 120ms ease-out, color 120ms ease-out, background-color 120ms ease-out; }
  .button--primary { border-color: var(--color-signal-1); color: var(--color-canvas); background: var(--color-signal-1); }
  .button--primary span { padding-left: var(--space-2); }
  .button--secondary { color: var(--color-ink-1); background: transparent; }
  .button:hover { border-color: var(--color-signal-2); }
  .button--primary:hover { color: var(--color-canvas); background: var(--color-signal-2); }
  .button--secondary:hover { color: var(--color-signal-2); background: var(--color-surface-selected); }
  .hero-note { max-width: 420px; margin: var(--space-4) 0 0; color: var(--color-ink-3); font: var(--type-caption) var(--font-ui); }
  .hero-aside { align-self: center; padding-left: var(--space-8); border-left: 1px solid var(--color-line-2); }
  .signal-line { display: flex; align-items: center; gap: var(--space-2); color: var(--color-ink-3); font: var(--type-overline) var(--font-mono); letter-spacing: 0.08em; text-transform: uppercase; }
  .signal-line__dot, .commit-marker { width: var(--space-2); height: var(--space-2); border-radius: var(--radius-pill); background: var(--color-signal-1); }
  .hero-aside__rule { width: 100%; margin: var(--space-8) 0; border-top: 1px solid var(--color-line-1); }
  .hero-aside__quote { max-width: 300px; margin-bottom: var(--space-8); color: var(--color-ink-1); font: var(--type-subheading) var(--font-ui); }
  .hero-aside__meta { display: flex; flex-wrap: wrap; gap: var(--space-4); color: var(--color-ink-3); font: var(--type-code) var(--font-mono); }
  .showcase, .features { padding: var(--space-20) 0; border-bottom: 1px solid var(--color-line-1); }
  .showcase { display: grid; grid-template-columns: minmax(240px, 0.8fr) minmax(0, 1.2fr); gap: var(--space-16); align-items: start; }
  .section-intro { max-width: 400px; }
  .section-intro p:last-child { color: var(--color-ink-2); font: var(--type-body) var(--font-ui); }
  .repository-preview { border: 1px solid var(--color-line-2); border-radius: var(--radius-panel); background: var(--color-surface-1); overflow: hidden; }
  .repository-preview__header, .repository-preview__description, .repository-preview__facts, .repository-preview__tree, .repository-preview__commit, .unavailable-note { margin-right: var(--space-6); margin-left: var(--space-6); }
  .repository-preview__header { display: flex; align-items: start; justify-content: space-between; gap: var(--space-4); padding: var(--space-6) 0 var(--space-4); }
  .repository-preview__owner { margin-bottom: var(--space-1); color: var(--color-ink-3); font: var(--type-code) var(--font-mono); }
  .repository-preview__header h3 { margin: 0; color: var(--color-ink-1); font: 650 var(--type-title) var(--font-ui); }
  .repository-preview__visibility { padding: var(--space-1) var(--space-2); border: 1px solid var(--color-line-2); border-radius: var(--radius-pill); color: var(--color-signal-1); font: var(--type-caption) var(--font-mono); }
  .repository-preview__description { margin-bottom: var(--space-6); color: var(--color-ink-2); font: var(--type-body) var(--font-ui); }
  .repository-preview__facts { display: flex; flex-wrap: wrap; gap: var(--space-4); padding: var(--space-4) 0; border-top: 1px solid var(--color-line-1); border-bottom: 1px solid var(--color-line-1); color: var(--color-ink-3); font: var(--type-caption) var(--font-mono); }
  .repository-preview__facts b { color: var(--color-ink-1); font-weight: 500; }
  .repository-preview__tree { margin-top: var(--space-4); }
  .tree-row { display: grid; grid-template-columns: var(--space-6) minmax(0, 1fr) auto; align-items: center; min-height: 40px; border-bottom: 1px solid var(--color-line-1); color: var(--color-ink-2); }
  .tree-row__icon { color: var(--color-signal-1); font: var(--type-body) var(--font-mono); }
  .tree-row code { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font: var(--type-code) var(--font-mono); }
  .tree-row__type { color: var(--color-ink-3); font: var(--type-caption) var(--font-mono); }
  .repository-preview__commit { display: flex; align-items: center; gap: var(--space-2); padding: var(--space-4) 0; color: var(--color-ink-2); font: var(--type-meta) var(--font-ui); }
  .repository-preview__commit code { margin-left: auto; color: var(--color-ink-3); font: var(--type-code) var(--font-mono); }
  .unavailable-note { margin-bottom: var(--space-5); color: var(--color-ink-3); font: var(--type-caption) var(--font-ui); }
  .section-intro--wide { max-width: 560px; margin-bottom: var(--space-10); }
  .feature-grid { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); border-top: 1px solid var(--color-line-1); }
  .feature-group { min-height: 280px; padding: var(--space-6) var(--space-6) 0 0; border-right: 1px solid var(--color-line-1); }
  .feature-group + .feature-group { padding-left: var(--space-6); }
  .feature-group:last-child { border-right: 0; }
  .feature-group__index { display: block; margin-bottom: var(--space-10); color: var(--color-signal-1); font: var(--type-code) var(--font-mono); }
  .feature-group p { min-height: 66px; margin-bottom: var(--space-6); color: var(--color-ink-2); font: var(--type-body) var(--font-ui); }
  ul { display: grid; gap: var(--space-3); margin: 0; padding: 0; list-style: none; color: var(--color-ink-3); font: var(--type-meta) var(--font-ui); }
  li { display: flex; gap: var(--space-2); align-items: baseline; }
  li span { color: var(--color-signal-1); font-family: var(--font-mono); }
  .closing { display: flex; align-items: end; justify-content: space-between; gap: var(--space-8); padding: var(--space-20) 0; }
  .closing h2 { max-width: 620px; margin-bottom: 0; font: 650 var(--type-title) var(--font-ui); }
  .text-link { color: var(--color-ink-1); font: 600 var(--type-body) var(--font-ui); text-underline-offset: var(--space-1); white-space: nowrap; }
  .text-link span { padding-left: var(--space-1); color: var(--color-signal-1); }
  .text-link:hover { color: var(--color-signal-2); }
  @media (max-width: 900px) { .landing__hero { grid-template-columns: 1fr; gap: var(--space-12); min-height: 0; } .hero-aside { align-self: start; padding: var(--space-6) 0 0; border-top: 1px solid var(--color-line-2); border-left: 0; } .showcase { grid-template-columns: 1fr; gap: var(--space-10); } }
  @media (max-width: 768px) { .feature-grid { grid-template-columns: 1fr; } .feature-group, .feature-group + .feature-group { min-height: 0; padding: var(--space-6) 0; border-right: 0; border-bottom: 1px solid var(--color-line-1); } .feature-group:last-child { border-bottom: 0; } .feature-group__index { margin-bottom: var(--space-6); } .feature-group p { min-height: 0; } }
  @media (max-width: 640px) { .landing { width: calc(100% - var(--space-6) * 2); } .landing__hero, .showcase, .features { padding: var(--space-12) 0; } h1 { font-size: 40px; } .hero-actions, .button { width: 100%; } .hero-actions { flex-direction: column; } .repository-preview__header, .repository-preview__description, .repository-preview__facts, .repository-preview__tree, .repository-preview__commit, .unavailable-note { margin-right: var(--space-4); margin-left: var(--space-4); } .closing { align-items: start; flex-direction: column; padding: var(--space-12) 0; } .closing h2 { font: 650 var(--type-heading) var(--font-ui); } }
  @media (prefers-reduced-motion: reduce) { .button { transition: none; } }
</style>
