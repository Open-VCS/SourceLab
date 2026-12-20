// Presentation only: the server schema remains the source of truth for settings.
// New sections are still accessible in General until explicitly categorised here.
export const instanceSettingGroups = [
  { id: 'general', label: 'Server settings', sections: ['instance', 'teams', 'features', 'markdown_embeds', 'webhooks'] },
  { id: 'access', label: 'Account and access', sections: ['authentication', 'security'] },
  { id: 'repositories', label: 'Repository policies', sections: ['repositories', 'mirroring'] },
  { id: 'ci', label: 'CI/CD policies', sections: ['ci'] },
  { id: 'storage', label: 'Backups and recovery', sections: ['backups', 'database_backups', 'database'] },
  { id: 'storage_backends', label: 'Storage backends', sections: ['lore_storage', 'packages', 'registry'] },
  { id: 'network', label: 'Network and Lore', sections: ['server', 'lore'] },
  { id: 'email', label: 'Email', sections: ['smtp'] },
  { id: 'observability', label: 'Metrics and logging', sections: ['metrics', 'logging'] },
  { id: 'extensions', label: 'Experiments', sections: ['labs', 'preview_plugins'] },
] as const;

export function instanceSettingGroup(section: string | null | undefined) {
  return instanceSettingGroups.find((group) => group.sections.some((key) => key === section))
    ?? instanceSettingGroups[0];
}

const descriptions: Readonly<Record<string, string>> = {
  instance: 'Configure the instance name, branding, and operating mode.',
  teams: 'Manage who can create Teams and repository access groups.',
  features: 'Choose which optional features are available.',
  markdown_embeds: 'Choose which external content providers viewers can opt to load.',
  authentication: 'Control registration and sign-in.',
  security: 'Configure session, certificate, and request security.',
  repositories: 'Set repository creation, visibility, and access policies.',
  ci: 'Manage when SourceLab runners can claim queued work.',
  mirroring: 'Configure managed Git and Lore mirroring.',
  backups: 'Configure and monitor scheduled instance backups.',
  database_backups: 'Configure and monitor the independent database backup schedule.',
  database: 'Review the database connection and configure the startup migration timeout.',
  packages: 'Configure storage for repository packages.',
  lore_storage: 'Review the active storage target for native Lore repositories. Changing it does not migrate repository data.',
  registry: 'Review SourceLab’s connection to a separately hosted container registry. Its storage is configured in the registry, not here.',
  lore: 'Configure the official Lore server and client connection.',
  server: 'Configure the web listener, public URL, and frontend.',
  webhooks: 'Pause or resume SourceLab-managed outbound webhook delivery.',
  smtp: 'Configure and test the outgoing mail relay.',
  metrics: 'Configure operational metrics.',
  logging: 'Configure instance logging.',
  labs: 'Opt in to experimental features.',
  preview_plugins: 'Choose which file previews are available.',
};

export function describeInstanceSection(section: string): string {
  return descriptions[section] ?? 'Review the configuration options in this section.';
}

export function currentInstanceSection(state: App.PageState, url: { searchParams: Pick<URLSearchParams, 'get'> }): string | null {
  return state.instanceSettingsSection === undefined
    ? url.searchParams.get('section')
    : state.instanceSettingsSection;
}
