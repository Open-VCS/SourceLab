<script lang="ts">
  import { goto } from '$app/navigation';
  import { untrack } from 'svelte';
  import SettingsSave from './SettingsSave.svelte';
  import SettingsSection from './SettingsSection.svelte';
  import { createSettingsSave, type RepositorySettingsSession } from './settings-session.svelte';

  let { session }: { session: RepositorySettingsSession } = $props();
  const settings = $derived(session.settings);

  let slug = $state(untrack(() => settings.repository.slug));
  let description = $state(untrack(() => settings.repository.description));
  let website = $state(untrack(() => settings.repository.website ?? ''));
  let topics = $state(untrack(() => (settings.repository.topics ?? []).join(', ')));
  const slugIsValid = $derived(slug.trim().length > 0 && slug.length <= 255);
  const currentTopics = $derived((settings.repository.topics ?? []).join(', '));
  const dirty = $derived(slug !== settings.repository.slug || description !== settings.repository.description
    || website !== (settings.repository.website ?? '') || topics !== currentTopics);

  const save = createSettingsSave(async () => {
    if (!dirty || !slugIsValid) return;
    const current = settings.repository;
    const draft = { slug, description, website, topics };
    const updated = await session.update({
      ...(draft.slug !== current.slug ? { slug: draft.slug } : {}),
      ...(draft.description !== current.description ? { description: draft.description } : {}),
      ...(draft.website !== (current.website ?? '') ? { website: draft.website } : {}),
      ...(draft.topics !== currentTopics ? { topics: draft.topics.split(',').map((topic) => topic.trim()).filter(Boolean) } : {}),
    });
    if (slug === draft.slug) slug = updated.repository.slug;
    if (description === draft.description) description = updated.repository.description;
    if (website === draft.website) website = updated.repository.website ?? '';
    if (topics === draft.topics) topics = (updated.repository.topics ?? []).join(', ');
    if (current.slug !== updated.repository.slug) {
      await goto(`${session.repositoryPath}/settings`);
    }
  });
</script>

<SettingsSection id="general" title="Naming and About">
  <form class="settings-form" onsubmit={(event) => { event.preventDefault(); void save.submit(); }}>
    <label class="field">
      <span id="repository-name-label">Repository name</span>
      <input type="text" aria-labelledby="repository-name-label" bind:value={slug} maxlength="255" required aria-describedby="name-help" />
      <span id="name-help" class="help">
        Changing the name changes its VersionLab web address, not its native Lore clone URL.
      </span>
    </label>

    <label class="field">
      <span id="repository-description-label">Description</span>
      <textarea aria-labelledby="repository-description-label" aria-describedby="description-length" bind:value={description} rows="3" maxlength="350" placeholder="Optional description"></textarea>
      <span id="description-length" class="help">{description.length} / 350 characters</span>
    </label>

    <label class="field">
      <span>Website</span>
      <input type="url" bind:value={website} maxlength="2048" placeholder="https://example.com" aria-describedby="website-help" />
      <span id="website-help" class="help">Optional. Use the full HTTP or HTTPS address.</span>
    </label>

    <label class="field">
      <span>Topics</span>
      <input type="text" bind:value={topics} maxlength="640" placeholder="lore, version-control" aria-describedby="topics-help" />
      <span id="topics-help" class="help">Up to 20 comma-separated topics. Use letters, digits and hyphens (30 characters per topic).</span>
    </label>

    <div class="meta-grid">
      <div><span>Identifier</span><code>{settings.repository.id}</code></div>
      <div><span>Created</span><strong>{new Date(settings.repository.created_at).toLocaleString()}</strong></div>
    </div>

    <SettingsSave {save} disabled={!slugIsValid || !dirty} label="Save general settings" />
  </form>
</SettingsSection>
