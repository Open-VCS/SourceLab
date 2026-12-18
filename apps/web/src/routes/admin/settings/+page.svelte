<script lang="ts">
  import FilePicker from '$lib/components/FilePicker.svelte';
  import MarkdownView from '$lib/components/MarkdownView.svelte';
  import { IconUploadValidationError, readIconUpload } from '$lib/icon-upload';
  import BackupStatusPanel from './BackupStatusPanel.svelte';
  import SMTPTestPanel from './SMTPTestPanel.svelte';
  import ConfigurationHistoryPanel from './ConfigurationHistoryPanel.svelte';
  import { beforeNavigate, goto } from '$app/navigation';
  import { resolve } from '$app/paths';
  import {
    fetchInstanceConfiguration,
    updateInstanceConfiguration,
    type ConfigurationSetting,
    type ConfigurationValue,
    type InstanceConfiguration,
  } from '$lib/api/instance-configuration';
  import { isRequestAccessDenied } from '$lib/api/request';
  import { authState, initialiseAuth } from '$lib/auth.svelte';
  import { refreshMarkdownEmbedPolicy } from '$lib/markdown-embed-policy.svelte';
  import { refreshPreviewPlugins } from '$lib/preview-plugins.svelte';
  import { instanceInfo, refreshInstanceInfo } from '$lib/instance-info.svelte';
  import { currentInstanceSection, describeInstanceSection, instanceSettingGroup } from '$lib/instance-setting-sections';
  import { page } from '$app/state';
  import { untrack } from 'svelte';

  initialiseAuth();

  let configuration = $state<InstanceConfiguration>();
  let drafts = $state<Record<string, string | boolean>>({});
  let activeSession: AbortController | undefined;
  let busy = $state(false);
  let error = $state('');
  let notice = $state('');
  let filter = $state('');

  const iconKey = 'instance.icon';
  const themeCatalogKey = 'instance.themes';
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

  async function chooseIcon(file: File): Promise<void> {
    const sequence = ++iconSequence;
    iconError = '';
    iconPending = true;
    try {
      const data = await readIconUpload(file);
      if (sequence !== iconSequence) return;
      drafts[iconKey] = data;
      iconSelection = file.name;
    } catch (cause) {
      if (sequence !== iconSequence) return;
      iconError = cause instanceof IconUploadValidationError
        ? cause.message
        : 'Could not read this icon. Try choosing the file again.';
    } finally {
      if (sequence === iconSequence) iconPending = false;
    }
  }

  function title(text: string): string {
    if (text === 'preview_plugins') return 'Plugins';
    if (text === 'teams') return 'Teams';
    if (text === 'ci') return 'Runner dispatch';
    if (text === 'smtp') return 'SMTP';
    if (text === 'lore_storage') return 'Lore repository storage';
    if (text === 'registry') return 'Container registry';
    return text.split(/[_-]/g)
      .map((part) => part.charAt(0).toUpperCase() + part.slice(1))
      .join(' ');
  }

  function choiceLabel(key: string, choice: string): string {
    if (key === 'instance.landing_mode') return choice.split('_').map(word => word.charAt(0).toUpperCase() + word.slice(1)).join(' ');
    if (key === 'lore_storage.backend') return choice === 'aws' ? 'S3 and DynamoDB' : 'Local filesystem';
    if (key === 'backups.scope') return choice === 'database' ? 'Database only' : 'Database and Lore repositories';
    if (key === 'backups.mode') return choice === 'incremental' ? 'Incremental (restic)' : 'Full archive (compressed tar)';
    if (key === 'backups.full_compression' || key === 'database_backups.full_compression') return choice === 'xz' ? 'XZ (.tar.xz)' : 'Gzip (.tar.gz)';
    return title(choice);
  }

  const sections = $derived([
    ...new Set(configuration?.settings.map((setting) => setting.section) ?? []),
  ]);
  const requestedSection = $derived(currentInstanceSection(page.state, page.url));
  const activeGroup = $derived(instanceSettingGroup(requestedSection));
  let expandedSections = $state<Record<string, boolean>>({});
  $effect(() => {
    const next = requestedSection || 'instance';
    // Respond to outer navigation and Back/Forward, not to accordion toggles.
    filter = '';
    expandedSections = { ...untrack(() => expandedSections), [next]: true };
  });
  const visibleSections = $derived(filter.trim()
    ? sections
    : sections.filter((section) => instanceSettingGroup(section).id === activeGroup.id));

  function toggleSection(section: string, expanded: boolean): void {
    expandedSections = { ...expandedSections, [section]: !expanded };
  }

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

  function display(setting: ConfigurationSetting, value: ConfigurationValue | undefined): string {
    if (typeof value === 'string' && setting.choices?.includes(value)) return choiceLabel(setting.key, value);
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

  beforeNavigate((navigation) => {
    if (!authState.isAdmin || (!iconPending && changed.length === 0)) return;
    // The editor stays mounted for section, search and history changes within it.
    if (navigation.shallow || (!navigation.willUnload && navigation.to?.route.id === navigation.from?.route.id)) return;
    // Never hold an administrator in the editor when reauthentication or terms acceptance is required.
    if (navigation.type === 'goto' && (navigation.to?.route.id === '/sign-in' || navigation.to?.route.id === '/terms')) return;
    // On reload/tab close, cancel asks the browser to show its native leave dialog.
    if (navigation.type === 'leave' || !window.confirm('Leave server settings without saving your changes?')) {
      navigation.cancel();
    }
  });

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
    const group = instanceSettingGroup(setting.section);
    const searchable = [setting.label, setting.key, setting.description, setting.environment ?? '',
      title(setting.section), describeInstanceSection(setting.section), group.label, group.id].join(' ').toLowerCase();
    return query.split(/\s+/).every((term) => searchable.includes(term));
  }

  const matchingSettings = $derived(configuration?.settings.filter(matches) ?? []);
  const matchingInlineSettings = $derived(matchingSettings.filter((setting) => setting.key !== themeCatalogKey));
  const showThemeSearchResult = $derived(Boolean(filter.trim()) &&
    matchingSettings.some((setting) => setting.key === themeCatalogKey));

  function clearConfiguration(): void {
    configuration = undefined;
    drafts = {};
    clearIconUpload();
  }

  function reportConfigurationError(cause: unknown, fallback: string): void {
    if (isRequestAccessDenied(cause)) clearConfiguration();
    error = cause instanceof Error ? cause.message : fallback;
  }

  async function loadConfiguration(): Promise<void> {
    const signal = activeSession?.signal;
    if (!signal || signal.aborted || busy) return;
    busy = true;
    error = '';
    notice = '';
    try {
      const response = await fetchInstanceConfiguration(signal);
      if (!signal.aborted) applyResponse(response);
    } catch (cause: unknown) {
      if (!signal.aborted) reportConfigurationError(cause, 'Unable to load instance configuration.');
    } finally {
      if (!signal.aborted) busy = false;
    }
  }

  async function saveConfiguration(event: SubmitEvent): Promise<void> {
    event.preventDefault();
    const signal = activeSession?.signal;
    if (!signal || signal.aborted || busy || iconPending || !configuration || changed.length === 0) return;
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
      } else if ((setting.key === 'backups.daily_utc' || setting.key === 'database_backups.daily_utc') &&
        (typeof raw !== 'string' || !/^([01][0-9]|2[0-3]):[0-5][0-9]$/.test(raw))) {
        error = `${setting.label} must be a valid UTC time (HH:MM).`;
        return;
      } else if (setting.type === 'list' && typeof raw === 'string') {
        changes[setting.key] = raw.split('\n').filter((line) => line !== '');
      } else {
        changes[setting.key] = raw;
      }
    }
    busy = true;
    try {
      const response = await updateInstanceConfiguration(configuration.revision, changes, signal);
      if (signal.aborted) return;
      void refreshInstanceInfo();
      if (Object.keys(changes).some((key) => key.startsWith('preview_plugins.'))) {
        void refreshPreviewPlugins({ force: true });
      }
      if (Object.keys(changes).some((key) => key.startsWith('markdown_embeds.'))) refreshMarkdownEmbedPolicy(true);
      const pending = response.settings.some((setting) => setting.restart_pending);
      applyResponse(response);
      notice = pending
        ? 'Configuration saved.'
        : 'Configuration saved and applied.';
    } catch (cause: unknown) {
      if (!signal.aborted) reportConfigurationError(cause, 'Unable to save instance configuration.');
    } finally {
      if (!signal.aborted) busy = false;
    }
  }

  $effect(() => {
    const status = authState.status;
    const actor = status === 'authenticated' && authState.isAdmin ? authState.user?.id : undefined;
    activeSession = undefined;
    clearConfiguration();
    busy = false;
    error = '';
    notice = '';
    if (status === 'anonymous') {
      void goto(resolve('/sign-in'), { replaceState: true });
    }
    if (!actor) return;
    const controller = new AbortController();
    activeSession = controller;
    untrack(() => void loadConfiguration());
    return () => controller.abort();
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
      <div class="setting-filter">
        <label class="filter-label" for="configuration-filter">Find a setting</label>
        <input id="configuration-filter" type="search" placeholder="Search all instance settings" bind:value={filter}
          disabled={busy} />
      </div>
      <form class="configuration-form" onsubmit={saveConfiguration} aria-busy={busy} novalidate>
          {#if showThemeSearchResult}
            <section class="settings-panel" aria-labelledby="theme-search-title">
              <div class="setting">
                <h2 id="theme-search-title">Theme catalog</h2>
                <p class="description">Manage themes and appearance defaults in the dedicated editor.</p>
                <div><a class="plain-link" href={resolve('/admin/appearance/themes')}>Manage themes</a></div>
              </div>
            </section>
          {/if}
          {#each visibleSections as section (section)}
            {@const settings = matchingInlineSettings.filter((setting) => setting.section === section)}
            {#if settings.length}
              {@const searching = Boolean(filter.trim())}
              {@const expanded = searching || (expandedSections[section] ?? section === (requestedSection || 'instance'))}
              {@const unsaved = changed.filter((setting) => setting.section === section).length}
              <section class="settings-panel" aria-labelledby={`title-${section}`}>
                <h2 class="panel-heading" id={`heading-${section}`}>
                  <button type="button" class="section-toggle" aria-expanded={expanded}
                    aria-controls={`section-${section}`} aria-labelledby={`title-${section}`}
                    aria-describedby={`description-${section}`} aria-disabled={searching || undefined}
                    onclick={() => { if (!searching) toggleSection(section, expanded); }}>
                    <span class="section-chevron" aria-hidden="true"></span>
                    <span class="section-copy"><span id={`title-${section}`}>{title(section)}</span>
                      <span id={`description-${section}`} class="description">{describeInstanceSection(section)}</span>
                    </span>
                    {#if unsaved}<span class="badge badge--pending">{unsaved} unsaved</span>{/if}
                  </button>
                </h2>
                <div class="section-body" id={`section-${section}`} hidden={!expanded}>
                {#if expanded}
                {#if !searching && section === 'backups'}
                  <BackupStatusPanel revision={configuration.revision} />
                {:else if !searching && section === 'database_backups'}
                  <BackupStatusPanel revision={configuration.revision} schedule="database" />
                {:else if !searching && section === 'smtp'}
                  <SMTPTestPanel email={authState.user?.email ?? ''}
                    configured={Boolean(configuration.settings.find((item) => item.key === 'smtp.address')?.value)} />
                {/if}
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
                      {#if readOnly || setting.key === iconKey}<strong class="setting-label">{setting.label}</strong>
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
                    {#if setting.restart_pending && !setting.sensitive && setting.running_value !== undefined}
                      <div class="limits">
                        <span>Currently running: {display(setting, setting.running_value)}</span>
                        <span>After restart: {display(setting, setting.value)}</span>
                      </div>
                    {/if}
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
                        <FilePicker label="Choose instance icon" accept="image/png,image/jpeg,.png,.jpg,.jpeg" describedBy={helpIds} disabled={busy} onselect={chooseIcon} />
                        {#if iconSelection}<p class="description" role="status">Selected {iconSelection}. Save changes to apply it.</p>
                        {:else if setting.value && drafts[iconKey] === ''}<p class="description" role="status">Save changes to restore the default icon.</p>{/if}
                        {#if iconError}<p class="status-message status-message--error" role="alert">{iconError}</p>{/if}
                        {#if drafts[iconKey]}
                          <button class="secondary" type="button" disabled={busy} onclick={() => { clearIconUpload(); drafts[iconKey] = ''; }}>Use default icon</button>
                        {/if}
                      {/if}
                    {:else if readOnly}
                      <p class="value" data-config-value={setting.key}>{setting.sensitive ? 'Hidden' : display(setting, setting.value)}</p>
                    {:else if setting.type === 'boolean'}
                      <div class="boolean-value">
                        <input id={inputId} type="checkbox" aria-describedby={helpIds} checked={drafts[setting.key] === true}
                          onchange={(event) => { drafts[setting.key] = event.currentTarget.checked; }} disabled={busy} />
                        <span>{drafts[setting.key] ? 'Enabled' : 'Disabled'}</span>
                      </div>
                    {:else if setting.key === 'authentication.web_policy_markdown' || setting.key === 'authentication.registration_welcome_markdown' || setting.key === 'instance.landing_markdown'}
                      <textarea id={inputId} rows="10" maxlength="16384" aria-describedby={helpIds}
                        value={String(drafts[setting.key] ?? '')} oninput={(event) => { drafts[setting.key] = event.currentTarget.value; }} disabled={busy}></textarea>
                      {#if drafts[setting.key]}
                        <details>
                          <summary>{setting.key === 'authentication.web_policy_markdown' ? 'Preview policy Markdown' : setting.key === 'instance.landing_markdown' ? 'Preview landing page' : 'Preview welcome message'}</summary>
                          <MarkdownView source={String(drafts[setting.key])} compact />
                        </details>
                      {/if}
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
                      <input id={inputId} type="time" aria-describedby={helpIds}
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
                        {#if !setting.sensitive && setting.default !== undefined}<span>Default: {setting.key === iconKey ? 'SourceLab icon' : display(setting, setting.default)}</span>{/if}
                      </div>
                    {/if}
                  </div>
                {/each}
                {/if}
                </div>
              </section>
            {/if}
          {/each}
          {#if filter.trim() && matchingInlineSettings.length === 0 && !showThemeSearchResult}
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
  .instance-page { width: calc(100% - var(--space-6) * 2); margin: var(--space-10) auto var(--space-16); }
  .page-heading { margin: 0 0 var(--space-6); }
  .eyebrow { color: var(--color-signal-1); font: var(--type-overline) var(--font-mono); text-transform: uppercase; letter-spacing: .12em; }
  h1 { margin: var(--space-2) 0; color: var(--color-ink-1); font: 650 var(--type-title) var(--font-ui); letter-spacing: -.035em; }
  .intro { margin: var(--space-3) 0 0; color: var(--color-ink-2); font: var(--type-body) var(--font-ui); }
  .restart-banner { margin: var(--space-5) 0; padding: var(--space-4); border: var(--border-width) solid var(--color-status-attention); border-inline-start-width: 4px; border-radius: var(--radius-panel); background: var(--color-surface-2); }
  .restart-banner p { margin: var(--space-1) 0 0; color: var(--color-ink-2); font: var(--type-body) var(--font-ui); }
  .summary { display: flex; flex-wrap: wrap; gap: var(--space-3) var(--space-8); margin: var(--space-5) 0; padding: var(--space-4); border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-panel); background: var(--color-surface-2); }
  .summary p { margin: var(--space-1) 0 0; color: var(--color-ink-1); font: var(--type-body) var(--font-ui); }
  .summary-label, .filter-label { color: var(--color-ink-2); font: 600 var(--type-caption) var(--font-ui); }
  .warnings { margin: var(--space-4) 0; padding: var(--space-3) var(--space-4); border: var(--border-width) solid var(--color-status-attention); border-radius: var(--radius-panel); color: var(--color-status-attention); font: var(--type-body) var(--font-ui); overflow-wrap: anywhere; }
  .warnings summary { cursor: pointer; }
  .setting-filter { display: grid; min-width: 0; gap: var(--space-1); margin: var(--space-5) 0; }
  .configuration-form { display: grid; min-width: 0; gap: var(--space-4); }
  .settings-panel { min-width: 0; border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-panel); background: var(--color-surface-1); }
  h2 { margin: 0; color: var(--color-ink-1); font: 600 var(--type-subheading) var(--font-ui); }
  .section-toggle { display: flex; width: 100%; gap: var(--space-3); align-items: center; text-align: start;
    background: transparent; border: 0; padding: var(--space-4); color: var(--color-ink-1);
    font: inherit; border-radius: var(--radius-panel); }
  .section-toggle:not([aria-disabled='true']):hover { background: var(--color-surface-2); }
  .section-toggle[aria-disabled='true'] { cursor: default; }
  .section-copy { display: grid; min-width: 0; gap: var(--space-1); flex: 1; }
  .section-chevron { width: .5rem; height: .5rem; margin-inline: .2rem; flex: none;
    border: solid currentColor; border-width: 0 1px 1px 0; transform: rotate(-45deg); }
  .section-toggle[aria-expanded='true'] .section-chevron { transform: rotate(45deg); }
  .section-body { border-top: var(--border-width) solid var(--color-line-1); }
  .setting { display: grid; grid-template-columns: minmax(0, 1fr); min-width: 0; gap: var(--space-2); padding: var(--space-4); }
  .setting + .setting { border-top: var(--border-width) solid var(--color-line-1); }
  .setting-header, .setting-meta, .limits, .badges { display: flex; align-items: center; flex-wrap: wrap; gap: var(--space-1) var(--space-3); }
  .setting-header { justify-content: space-between; gap: var(--space-2); }
  .setting-label { color: var(--color-ink-1); font: 600 var(--type-body) var(--font-ui); }
  .description, .read-only-note, .value { margin: 0; color: var(--color-ink-2); font: var(--type-body) var(--font-ui); overflow-wrap: anywhere; }
  .setting-meta, .limits { color: var(--color-ink-2); font: var(--type-caption) var(--font-ui); }
  code { overflow-wrap: anywhere; font: var(--type-caption) var(--font-mono); }
  .badge { flex: none; padding: var(--space-1) var(--space-2); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-pill); color: var(--color-ink-2); font: var(--type-caption) var(--font-ui); }
  .badge--pending { color: var(--color-status-attention); border-color: currentColor; }
  .read-only-note { font: var(--type-caption) var(--font-ui); }
  .value { padding: var(--space-2) var(--space-3); border: var(--border-width) dashed var(--color-line-2); border-radius: var(--radius-control); background: var(--color-surface-2); }
  input:not([type='checkbox']), textarea, select { width: 100%; min-width: 0; min-height: 40px; padding: var(--space-2) var(--space-3); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); color: var(--color-ink-1); background: var(--color-surface-2); font: var(--type-body) var(--font-ui); }
  textarea { resize: vertical; }
  .boolean-value { display: flex; min-height: 40px; align-items: center; gap: var(--space-2); color: var(--color-ink-2); font: var(--type-body) var(--font-ui); }
  .boolean-value input { width: 18px; height: 18px; margin: 0; accent-color: var(--color-signal-1); }
  .actions { display: flex; flex-wrap: wrap; justify-content: space-between; align-items: center; gap: var(--space-3); padding: var(--space-3) var(--space-4); border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-panel); color: var(--color-ink-2); background: var(--color-surface-2); font: var(--type-caption) var(--font-ui); }
  .actions--pinned { position: sticky; z-index: 1; bottom: var(--space-2); }
  .actions > div { display: flex; flex-wrap: wrap; gap: var(--space-2); }
  .primary { border: var(--border-width) solid var(--color-signal-1); color: var(--color-canvas); background: var(--color-signal-1); }
  .secondary { border: var(--border-width) solid var(--color-line-2); color: var(--color-ink-1); background: var(--color-surface-1); }
  .secondary:hover { border-color: var(--color-signal-1); }
  button:disabled { cursor: default; opacity: .62; }
  .status-message { padding: var(--space-3) var(--space-4); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-panel); color: var(--color-ink-2); font: var(--type-body) var(--font-ui); overflow-wrap: anywhere; }
  .actions .status-message { flex-basis: 100%; margin: 0; }
  .status-message--error { border-color: var(--color-status-error); color: var(--color-status-error); }
  .status-message--success, .plain-link { color: var(--color-signal-1); }
  @media (max-width: 700px) {
    .instance-page { width: calc(100% - var(--space-3) * 2); margin-top: var(--space-5); }
    .summary { display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 1fr); gap: var(--space-3); }
  }
</style>
