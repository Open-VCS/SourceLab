<script lang="ts">
  import BackupStatusPanel from './BackupStatusPanel.svelte';
  import SMTPTestPanel from './SMTPTestPanel.svelte';
  import ConfigurationHistoryPanel from './ConfigurationHistoryPanel.svelte';
  import { afterNavigate, goto } from '$app/navigation';
  import { resolve } from '$app/paths';
  import {
    fetchInstanceConfiguration,
    updateInstanceConfiguration,
    type ConfigurationSetting,
    type ConfigurationValue,
    type InstanceConfiguration,
  } from '$lib/api/instance-configuration';
  import { authState, initialiseAuth } from '$lib/auth.svelte';
  import { refreshPreviewPlugins } from '$lib/preview-plugins.svelte';
  import { instanceInfo, refreshInstanceInfo } from '$lib/instance-info.svelte';
  import { groupInstanceSections } from '$lib/instance-setting-sections';
  import { page } from '$app/state';

  initialiseAuth();

  let configuration = $state<InstanceConfiguration>();
  let drafts = $state<Record<string, string | boolean>>({});
  let requested = $state(false);
  let busy = $state(false);
  let error = $state('');
  let notice = $state('');
  let filter = $state('');

  const iconKey = 'instance.icon';
  let iconSelection = $state('');
  let iconError = $state('');
  let iconPending = $state(false);
  let iconSequence = 0;

  function clearIconUpload(): void {
    iconSequence++;
    iconPending = false;
    iconSelection = '';
    iconError = '';
  }

  async function chooseIcon(input: HTMLInputElement): Promise<void> {
    const file = input.files?.[0];
    input.value = '';
    if (!file) return;
    const sequence = ++iconSequence;
    iconError = '';
    if (file.size < 1 || file.size > 64 * 1024) {
      iconPending = false;
      iconError = 'Choose a PNG or JPEG no larger than 64 KiB.';
      return;
    }
    iconPending = true;
    try {
      const bytes = new Uint8Array(await file.arrayBuffer());
      if (sequence !== iconSequence) return;
      const png = [137, 80, 78, 71, 13, 10, 26, 10].every((byte, index) => byte === bytes[index]);
      const jpeg = bytes[0] === 255 && bytes[1] === 216 && bytes[2] === 255;
      if (!png && !jpeg) {
        iconError = 'Choose a PNG or JPEG image. SVG and other formats are not supported.';
        return;
      }
      const encoded = btoa(Array.from(bytes, (byte) => String.fromCharCode(byte)).join(''));
      drafts[iconKey] = `data:image/${png ? 'png' : 'jpeg'};base64,${encoded}`;
      iconSelection = file.name;
    } catch {
      if (sequence === iconSequence) iconError = 'Could not read this icon. Try choosing the file again.';
    } finally {
      if (sequence === iconSequence) iconPending = false;
    }
  }

  function title(text: string): string {
    if (text === 'preview_plugins') return 'Plugins';
    if (text === 'teams') return 'Teams';
    if (text === 'smtp') return 'SMTP';
    return text.split(/[_-]/g)
      .map((part) => part.charAt(0).toUpperCase() + part.slice(1))
      .join(' ');
  }

  function choiceLabel(key: string, choice: string): string {
    if (key === 'backups.scope') return choice === 'database' ? 'Database only' : 'Database and Lore repositories';
    if (key === 'backups.mode') return choice === 'incremental' ? 'Incremental (restic)' : 'Full archive (compressed tar)';
    if (key === 'backups.full_compression' || key === 'database_backups.full_compression') return choice === 'xz' ? 'XZ (.tar.xz)' : 'Gzip (.tar.gz)';
    return title(choice);
  }

  const sections = $derived([
    ...new Set(configuration?.settings.map((setting) => setting.section) ?? []),
  ]);
  const sectionGroups = $derived(groupInstanceSections(sections));
  const requestedSection = $derived(page.url.searchParams.get('section') ?? '');
  afterNavigate(({ from, to }) => {
    if (from?.route.id === '/admin/settings' && to?.route.id === '/admin/settings' &&
      from.url.searchParams.get('section') !== to.url.searchParams.get('section')) filter = '';
  });
  const activeSection = $derived(sections.includes(requestedSection) ? requestedSection : sections[0] || '');

  function selectSection(section: string): void {
    filter = '';
    if (!sections.includes(section) || requestedSection === section) return;
    const url = new URL(page.url);
    url.searchParams.set('section', section);
    void goto(url, { noScroll: true, keepFocus: true });
  }
  const visibleSections = $derived(filter.trim() ? sections : [activeSection]);
  const pendingCount = $derived(
    configuration?.settings.filter((setting) => setting.restart_pending).length ?? 0,
  );

  function asDraft(value: ConfigurationValue | undefined): string | boolean {
    if (typeof value === 'boolean') return value;
    if (Array.isArray(value)) return value.join('\n');
    return value === undefined ? '' : String(value);
  }

  function canEdit(setting: ConfigurationSetting): boolean {
    return setting.editable && !setting.sensitive && setting.source !== 'environment';
  }

  function display(value: ConfigurationValue | undefined): string {
    if (value === undefined || value === '') return 'Not set';
    if (typeof value === 'boolean') return value ? 'Enabled' : 'Disabled';
    if (Array.isArray(value)) return value.length > 0 ? value.join(', ') : 'None';
    return String(value);
  }

  function applyResponse(response: InstanceConfiguration): void {
    clearIconUpload();
    configuration = response;
    drafts = Object.fromEntries(
      response.settings.filter(canEdit)
        .map((setting) => [setting.key, asDraft(setting.value)]),
    );
  }

  const changed = $derived(configuration?.settings.filter((setting) =>
    Object.hasOwn(drafts, setting.key) && drafts[setting.key] !== asDraft(setting.value),
  ) ?? []);

  function matches(setting: ConfigurationSetting): boolean {
    const dayKey = setting.key === `${setting.section}.weekday` ? 'weekly'
      : setting.key === `${setting.section}.month_day` ? 'monthly' : null;
    if (dayKey && (setting.section === 'backups' || setting.section === 'database_backups') && !filter.trim()) {
      const key = `${setting.section}.frequency`;
      const frequency = drafts[key] ?? configuration?.settings.find((entry) => entry.key === key)?.value ?? 'daily';
      if (frequency !== dayKey) return false;
    }
    const query = filter.trim().toLowerCase();
    if (!query) return true;
    const group = sectionGroups.find((entry) => entry.sections.includes(setting.section));
    const searchable = [setting.label, setting.key, setting.description, setting.environment ?? '',
      title(setting.section), group?.label ?? ''].join(' ').toLowerCase();
    return query.split(/\s+/).every((term) => searchable.includes(term));
  }

  async function loadConfiguration(): Promise<void> {
    busy = true;
    error = '';
    notice = '';
    try {
      applyResponse(await fetchInstanceConfiguration());
    } catch (cause: unknown) {
      error = cause instanceof Error ? cause.message : 'Unable to load instance configuration.';
    } finally {
      busy = false;
    }
  }

  async function saveConfiguration(event: SubmitEvent): Promise<void> {
    event.preventDefault();
    if (busy || iconPending || !configuration || changed.length === 0) return;
    error = '';
    notice = '';
    const changes: Record<string, ConfigurationValue> = {};
    for (const setting of changed) {
      const raw = drafts[setting.key];
      if (raw === undefined) continue;
      if (setting.type === 'integer') {
        if (typeof raw !== 'string' || !/^-?[0-9]+$/.test(raw) || !Number.isSafeInteger(Number(raw))) {
          error = `${setting.label} must be a whole number.`;
          return;
        }
        changes[setting.key] = Number(raw);
      } else if (setting.type === 'list' && typeof raw === 'string') {
        changes[setting.key] = raw.split('\n').filter((line) => line !== '');
      } else {
        changes[setting.key] = raw;
      }
    }
    busy = true;
    try {
      const response = await updateInstanceConfiguration(configuration.revision, changes);
      void refreshInstanceInfo();
      if (Object.keys(changes).some((key) => key.startsWith('preview_plugins.'))) {
        void refreshPreviewPlugins({ force: true });
      }
      const pending = response.settings.some((setting) => setting.restart_pending);
      applyResponse(response);
      notice = pending
        ? 'Configuration saved.'
        : 'Configuration saved and applied.';
    } catch (cause: unknown) {
      error = cause instanceof Error ? cause.message : 'Unable to save instance configuration.';
    } finally {
      busy = false;
    }
  }

  $effect(() => {
    if (authState.status === 'anonymous') {
      void goto(resolve('/sign-in'), { replaceState: true });
    } else if (authState.isAdmin && !requested) {
      requested = true;
      void loadConfiguration();
    }
  });
</script>

<svelte:head>
  <title>Server settings — SourceLab</title>
  <meta name="description" content="Manage the persistent SourceLab instance configuration." />
</svelte:head>

<section class="instance-page" aria-labelledby="instance-title">
  <header class="page-heading">
    <p class="eyebrow">Instance administration</p>
    <h1 id="instance-title">Server settings</h1>
    <p class="intro">Manage the settings for this SourceLab instance. Saved changes go to the server’s TOML file.</p>
    {#if authState.isAdmin}
      <div class="section-links">
        <a class="plain-link" href={resolve('/admin/stats')}>Stats and usage</a>
        <a class="plain-link" href={resolve('/admin/system-hooks')}>System hooks</a>
      </div>
    {/if}
  </header>

  {#if authState.status === 'loading'}
    <p class="status-message" role="status">Checking your session…</p>
  {:else if authState.isAuthenticated && !authState.isAdmin}
    <p class="status-message" role="alert">Only an instance administrator can manage server settings.</p>
    <a class="plain-link" href={resolve('/dashboard')}>Back to dashboard</a>
  {:else if authState.isAdmin}
    {#if configuration}
      <div aria-live="polite">
        {#if pendingCount > 0}
          <div class="restart-banner">
            <h2>Instance restart required</h2>
            <p>{pendingCount === 1 ? '1 saved setting takes' : `${pendingCount} saved settings take`} effect after you restart SourceLab. You can keep making changes in the meantime.</p>
          </div>
        {/if}
      </div>
      <div class="summary">
        <div>
          <span class="summary-label">Precedence</span>
          <p>Environment → TOML → defaults</p>
        </div>
        <div>
          <span class="summary-label">Activation</span>
          <p>{pendingCount > 0 ? `${pendingCount} pending restart` : 'No restart pending'}</p>
        </div>
        <div>
          <span class="summary-label">Website messages</span>
          <p><a class="plain-link" href={resolve('/admin/announcements')}>Announcements</a></p>
        </div>
      </div>
      {#if configuration.warnings?.length}
        <details class="warnings">
          <summary>Configuration warnings ({configuration.warnings.length})</summary>
          <ul>{#each configuration.warnings as warning}<li>{warning}</li>{/each}</ul>
        </details>
      {/if}
      <ConfigurationHistoryPanel revision={configuration.revision} />
      <div class="configuration-layout">
        <aside class="navigation" aria-label="Configuration sections">
          <div class="setting-filter">
            <label class="filter-label" for="configuration-filter">Find a setting</label>
            <input id="configuration-filter" class="filter" type="search" placeholder="Search settings" bind:value={filter} />
          </div>
          <div class="section-select">
            <label class="filter-label" for="configuration-section">Configuration section</label>
            <select id="configuration-section" value={activeSection} onchange={(event) => selectSection(event.currentTarget.value)}>
              {#each sectionGroups as group (group.id)}
                <optgroup label={group.label}>
                  {#each group.sections as section (section)}<option value={section}>{title(section)}</option>{/each}
                </optgroup>
              {/each}
            </select>
          </div>
          <div class="section-directory">
            {#each sectionGroups as group (group.id)}
              <section aria-labelledby={`category-${group.id}`}>
                <h2 id={`category-${group.id}`}>{group.label}</h2>
                <ul class="section-list">
                  {#each group.sections as section (section)}
                    <li>
                      <button type="button" aria-current={section === activeSection && !filter.trim() ? 'true' : undefined}
                        onclick={() => selectSection(section)}>
                        {title(section)}
                        <span>{configuration.settings.filter((setting) => setting.section === section).length}</span>
                      </button>
                    </li>
                  {/each}
                </ul>
              </section>
            {/each}
          </div>
        </aside>
        <form class="configuration-form" onsubmit={saveConfiguration} aria-busy={busy}>
          {#if activeSection === 'backups' && !filter.trim()}
            <BackupStatusPanel revision={configuration.revision} />
          {:else if activeSection === 'database_backups' && !filter.trim()}
            <BackupStatusPanel revision={configuration.revision} schedule="database" />
          {:else if activeSection === 'smtp' && !filter.trim()}
            <SMTPTestPanel email={authState.user?.email ?? ''}
              configured={Boolean(configuration.settings.find((item) => item.key === 'smtp.address')?.value)} />
          {/if}
          {#each visibleSections as section (section)}
            {@const settings = configuration.settings.filter((setting) => setting.section === section && matches(setting))}
            {#if settings.length}
              <section class="settings-panel" aria-labelledby={`heading-${section}`}>
                <div class="panel-heading">
                  <h2 id={`heading-${section}`}>{title(section)}</h2>
                  <span>{settings.length} {settings.length === 1 ? 'setting' : 'settings'}</span>
                </div>
                {#if section === 'preview_plugins'}
                  <div class="setting">
                    <a class="plain-link" href={resolve('/admin/plugins')}>Browse signed preview packages</a>
                    <p class="description">Install optional third-party file preview profiles from trusted publishers.</p>
                  </div>
                {/if}
                {#each settings as setting (setting.key)}
                  {@const inputId = `config-${setting.key}`}
                  {@const helpIds = setting.constraints || setting.default !== undefined ? `${inputId}-help ${inputId}-limits` : `${inputId}-help`}
                  {@const readOnly = !canEdit(setting)}
                  <div class="setting">
                    <div class="setting-header">
                      {#if readOnly}<strong class="setting-label">{setting.label}</strong>
                      {:else}<label class="setting-label" for={inputId}>{setting.label}</label>{/if}
                      <div class="badges">
                        {#if readOnly}<span class="badge">Read-only</span>{/if}
                        <span class="badge" class:badge--pending={setting.restart_pending}>
                          {setting.restart_pending ? 'Restart pending' : setting.restart_required ? 'Requires restart' : 'Applies immediately'}
                        </span>
                      </div>
                    </div>
                    <p class="description" id={`${inputId}-help`}>{setting.description}</p>
                    <div class="setting-meta">
                      <code>{setting.key}</code>
                      <span>{setting.source === 'environment' ? 'Environment override' : setting.source === 'toml' ? 'TOML value' : 'Built-in default'}</span>
                    </div>
                    {#if readOnly}
                      <p class="read-only-note">
                        <strong>Why it’s read-only:</strong>
                        {#if setting.read_only_reason}
                          {setting.read_only_reason}
                        {:else if setting.sensitive}
                          This is a credential or secret-file setting. SourceLab keeps its value out of the browser.
                        {:else if setting.source === 'environment'}
                          <code>{setting.environment ?? 'The deployment environment'}</code> overrides the TOML value.
                        {:else}
                          This setting is controlled by the deployment. Edit it in the server’s TOML file.
                        {/if}
                      </p>
                    {/if}
                    {#if setting.key === iconKey}
                      <div class="icon-setting">
                        {#if instanceInfo.iconURL}
                          <img src={instanceInfo.iconURL} alt="Current instance icon" width="40" height="40" />
                        {/if}
                        <span>{setting.value ? 'Custom icon saved' : 'Using the default SourceLab icon'}</span>
                      </div>
                      {#if !readOnly}
                        <input id={inputId} type="file" accept="image/png,image/jpeg,.png,.jpg,.jpeg" aria-describedby={helpIds}
                          disabled={busy} onchange={(event) => void chooseIcon(event.currentTarget)} />
                        {#if iconSelection}<p class="description" role="status">Selected {iconSelection}. Save changes to apply it.</p>
                        {:else if setting.value && drafts[iconKey] === ''}<p class="description" role="status">Save changes to restore the default icon.</p>{/if}
                        {#if iconError}<p class="status-message status-message--error" role="alert">{iconError}</p>{/if}
                        {#if drafts[iconKey]}
                          <button class="secondary" type="button" disabled={busy} onclick={() => { clearIconUpload(); drafts[iconKey] = ''; }}>Use default icon</button>
                        {/if}
                      {/if}
                    {:else if readOnly}
                      <p class="value" data-config-value={setting.key}>{setting.sensitive ? 'Hidden' : display(setting.value)}</p>
                    {:else if setting.type === 'boolean'}
                      <div class="boolean-value">
                        <input id={inputId} type="checkbox" aria-describedby={helpIds} checked={drafts[setting.key] === true}
                          onchange={(event) => { drafts[setting.key] = event.currentTarget.checked; }} disabled={busy} />
                        <span>{drafts[setting.key] ? 'Enabled' : 'Disabled'}</span>
                      </div>
                    {:else if setting.type === 'list'}
                      <textarea id={inputId} rows="3" aria-describedby={helpIds} placeholder="One entry per line"
                        value={String(drafts[setting.key] ?? '')} oninput={(event) => { drafts[setting.key] = event.currentTarget.value; }} disabled={busy}></textarea>
                    {:else if setting.choices && setting.choices.length}
                      <select id={inputId} aria-describedby={helpIds} value={String(drafts[setting.key] ?? '')}
                        onchange={(event) => { drafts[setting.key] = event.currentTarget.value; }} disabled={busy}>
                        {#each setting.choices as choice (choice)}
                          <option value={choice}>{choiceLabel(setting.key, choice)}</option>
                        {/each}
                      </select>
                    {:else if setting.key === 'backups.daily_utc' || setting.key === 'database_backups.daily_utc'}
                      <input id={inputId} type="time" aria-describedby={helpIds} required
                        value={String(drafts[setting.key] ?? '')}
                        oninput={(event) => { drafts[setting.key] = event.currentTarget.value; }} disabled={busy} />
                    {:else}
                      <input id={inputId} type="text" inputmode={setting.type === 'integer' ? 'numeric' : 'text'}
                        aria-describedby={helpIds} value={String(drafts[setting.key] ?? '')}
                        oninput={(event) => { drafts[setting.key] = event.currentTarget.value; }} disabled={busy} />
                    {/if}
                    {#if setting.constraints || (!setting.sensitive && setting.default !== undefined)}
                      <div class="limits" id={`${inputId}-limits`}>
                        {#if setting.constraints}<span>{setting.constraints}</span>{/if}
                        {#if !setting.sensitive && setting.default !== undefined}<span>Default: {setting.key === iconKey ? 'SourceLab icon' : display(setting.default)}</span>{/if}
                      </div>
                    {/if}
                  </div>
                {/each}
              </section>
            {/if}
          {/each}
          {#if filter.trim() && !configuration.settings.some(matches)}
            <p class="status-message" role="status">No settings found. Try a category, name, key, or environment variable.</p>
          {/if}
          <div class="actions" class:actions--pinned={changed.length > 0 || Boolean(error) || Boolean(notice)}>
            {#if error}<p class="status-message status-message--error" role="alert">{error}</p>{/if}
            {#if notice}<p class="status-message status-message--success" role="status">{notice}</p>{/if}
            <span aria-live="polite">{changed.length === 0 ? 'No unsaved changes' : `${changed.length} unsaved ${changed.length === 1 ? 'change' : 'changes'}`}</span>
            <div>
              <button type="button" class="secondary" disabled={busy} onclick={loadConfiguration}>
                {changed.length ? 'Discard and reload' : 'Reload'}
              </button>
              <button type="submit" class="primary" disabled={busy || iconPending || changed.length === 0}>{busy ? 'Working…' : 'Save changes'}</button>
            </div>
          </div>
        </form>
      </div>
    {:else if error}
      <p class="status-message status-message--error" role="alert">{error}</p>
      <button class="secondary" type="button" disabled={busy} onclick={loadConfiguration}>Try again</button>
    {:else}
      <p class="status-message" role="status">Loading configuration…</p>
    {/if}
  {/if}
</section>

<style>
  .icon-setting { display: flex; align-items: center; gap: var(--space-2); color: var(--color-ink-2); font: var(--type-meta) var(--font-ui); }
  .icon-setting img { width: 40px; height: 40px; object-fit: contain; }

  button { min-height: 40px; padding: var(--space-2) var(--space-3); border-radius: var(--radius-control); font: 600 var(--type-meta) var(--font-ui); cursor: pointer; }
  .instance-page { width: min(var(--layout-forge), calc(100% - var(--space-6) * 2)); margin: var(--space-10) auto var(--space-16); }
  .section-links { display: flex; flex-wrap: wrap; gap: var(--space-3); }
  .page-heading { margin: 0 0 var(--space-6); }
  .eyebrow { color: var(--color-signal-1); font: var(--type-overline) var(--font-mono); text-transform: uppercase; letter-spacing: .12em; }
  h1 { margin: var(--space-2) 0; color: var(--color-ink-1); font: 650 var(--type-title) var(--font-ui); letter-spacing: -.035em; }
  .intro { margin: var(--space-3) 0 0; color: var(--color-ink-2); font: var(--type-body) var(--font-ui); }
  .restart-banner { margin: var(--space-5) 0; padding: var(--space-4); border: 1px solid var(--color-status-attention); border-inline-start-width: 4px; border-radius: var(--radius-panel); background: var(--color-surface-2); }
  .restart-banner p { margin: var(--space-1) 0 0; color: var(--color-ink-2); font: var(--type-body) var(--font-ui); }
  .summary { display: flex; flex-wrap: wrap; gap: var(--space-3) var(--space-8); margin: var(--space-5) 0; padding: var(--space-4); border: 1px solid var(--color-line-1); border-radius: var(--radius-panel); background: var(--color-surface-2); }
  .summary p { margin: var(--space-1) 0 0; color: var(--color-ink-1); font: var(--type-body) var(--font-ui); }
  .summary-label, .filter-label { color: var(--color-ink-2); font: 600 var(--type-caption) var(--font-ui); }
  .warnings { margin: var(--space-4) 0; padding: var(--space-3) var(--space-4); border: 1px solid var(--color-status-attention); border-radius: var(--radius-panel); color: var(--color-status-attention); font: var(--type-body) var(--font-ui); overflow-wrap: anywhere; }
  .warnings summary { cursor: pointer; }
  .configuration-layout { display: grid; grid-template-columns: minmax(175px, 224px) minmax(0, 1fr); gap: var(--space-5); align-items: start; }
  .navigation { display: grid; min-width: 0; gap: var(--space-2); padding: var(--space-3); border: 1px solid var(--color-line-1); border-radius: var(--radius-panel); }
  .section-select { display: none; }
  .setting-filter { display: grid; min-width: 0; gap: var(--space-1); }
  .section-list { display: grid; grid-template-columns: minmax(0, 1fr); gap: var(--space-1); margin: 0; padding: 0; list-style: none; }
  .section-list button { display: flex; width: 100%; min-height: 40px; align-items: center; justify-content: space-between; gap: var(--space-2); padding: var(--space-2); border: 1px solid transparent; color: var(--color-ink-2); background: transparent; text-align: start; overflow-wrap: anywhere; }
  .section-list button:hover, .section-list button[aria-current='true'] { border-color: var(--color-line-1); background: var(--color-surface-selected); color: var(--color-signal-1); }
  .section-list span { font: var(--type-caption) var(--font-mono); }
  .configuration-form { display: grid; min-width: 0; gap: var(--space-4); }
  .settings-panel { min-width: 0; border: 1px solid var(--color-line-2); border-radius: var(--radius-panel); background: var(--color-surface-1); }
  .panel-heading { display: flex; align-items: baseline; justify-content: space-between; gap: var(--space-3); padding: var(--space-4); border-bottom: 1px solid var(--color-line-1); }
  h2 { margin: 0; color: var(--color-ink-1); font: 600 var(--type-subheading) var(--font-ui); }
  .panel-heading span { color: var(--color-ink-2); font: var(--type-caption) var(--font-ui); }
  .setting { display: grid; grid-template-columns: minmax(0, 1fr); min-width: 0; gap: var(--space-2); padding: var(--space-4); }
  .setting + .setting { border-top: 1px solid var(--color-line-1); }
  .setting-header, .setting-meta, .limits, .badges { display: flex; align-items: center; flex-wrap: wrap; gap: var(--space-1) var(--space-3); }
  .setting-header { justify-content: space-between; gap: var(--space-2); }
  .setting-label { color: var(--color-ink-1); font: 600 var(--type-body) var(--font-ui); }
  .description, .read-only-note, .value { margin: 0; color: var(--color-ink-2); font: var(--type-body) var(--font-ui); overflow-wrap: anywhere; }
  .setting-meta, .limits { color: var(--color-ink-2); font: var(--type-caption) var(--font-ui); }
  code { overflow-wrap: anywhere; font: var(--type-caption) var(--font-mono); }
  .badge { flex: none; padding: var(--space-1) var(--space-2); border: 1px solid var(--color-line-2); border-radius: var(--radius-pill); color: var(--color-ink-2); font: var(--type-caption) var(--font-ui); }
  .badge--pending { color: var(--color-status-attention); border-color: currentColor; }
  .read-only-note { font: var(--type-caption) var(--font-ui); }
  .value { padding: var(--space-2) var(--space-3); border: 1px dashed var(--color-line-2); border-radius: var(--radius-control); background: var(--color-surface-2); }
  input:not([type='checkbox']), textarea, select { width: 100%; min-width: 0; min-height: 40px; padding: var(--space-2) var(--space-3); border: 1px solid var(--color-line-2); border-radius: var(--radius-control); color: var(--color-ink-1); background: var(--color-surface-2); font: var(--type-body) var(--font-ui); }
  textarea { resize: vertical; }
  .boolean-value { display: flex; min-height: 40px; align-items: center; gap: var(--space-2); color: var(--color-ink-2); font: var(--type-body) var(--font-ui); }
  .boolean-value input { width: 18px; height: 18px; margin: 0; accent-color: var(--color-signal-1); }
  .actions { display: flex; flex-wrap: wrap; justify-content: space-between; align-items: center; gap: var(--space-3); padding: var(--space-3) var(--space-4); border: 1px solid var(--color-line-1); border-radius: var(--radius-panel); color: var(--color-ink-2); background: var(--color-surface-2); font: var(--type-caption) var(--font-ui); }
  .actions--pinned { position: sticky; z-index: 1; bottom: var(--space-2); }
  .actions > div { display: flex; flex-wrap: wrap; gap: var(--space-2); }
  .primary { border: 1px solid var(--color-signal-1); color: var(--color-canvas); background: var(--color-signal-1); }
  .secondary { border: 1px solid var(--color-line-2); color: var(--color-ink-1); background: var(--color-surface-1); }
  .secondary:hover { border-color: var(--color-signal-1); }
  button:disabled { cursor: default; opacity: .62; }
  .status-message { padding: var(--space-3) var(--space-4); border: 1px solid var(--color-line-2); border-radius: var(--radius-panel); color: var(--color-ink-2); font: var(--type-body) var(--font-ui); overflow-wrap: anywhere; }
  .actions .status-message { flex-basis: 100%; margin: 0; }
  .status-message--error { border-color: var(--color-status-error); color: var(--color-status-error); }
  .status-message--success, .plain-link { color: var(--color-signal-1); }
  @media (max-width: 700px) {
    .instance-page { width: calc(100% - var(--space-3) * 2); margin-top: var(--space-5); }
    .summary { display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 1fr); gap: var(--space-3); }
    .configuration-layout { grid-template-columns: minmax(0, 1fr); }
    .navigation { grid-template-columns: minmax(0, 1fr) minmax(0, 1fr); }
    .section-list { display: none; }
    .section-select { display: grid; min-width: 0; gap: var(--space-1); }
  }
  .section-directory { display: grid; gap: var(--space-4); }
  .section-directory h2 { margin: 0 0 var(--space-2); color: var(--color-ink-2); font: var(--type-caption) var(--font-ui); font-weight: 650; }
  @media (max-width: 700px) { .section-directory { display: none; } }
</style>
