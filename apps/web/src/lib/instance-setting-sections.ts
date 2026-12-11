// Presentation only: sections and settings still come from the server schema.
// Unrecognised sections remain visible rather than silently losing new settings.
const directory = [
  { id: 'general', label: 'General', sections: ['instance', 'organisations', 'features'] },
  { id: 'access', label: 'Account and access', sections: ['authentication', 'security'] },
  { id: 'repositories', label: 'Repositories and mirrors', sections: ['repositories', 'mirroring'] },
  { id: 'storage', label: 'Storage and recovery', sections: ['database', 'packages', 'backups', 'database_backups'] },
  { id: 'network', label: 'Network and native Lore', sections: ['server', 'lore'] },
  { id: 'observability', label: 'Metrics and logging', sections: ['metrics', 'logging'] },
  { id: 'extensions', label: 'Extensions and experiments', sections: ['preview_plugins', 'labs'] },
] as const;

export function groupInstanceSections(available: readonly string[]) {
  const covered = new Set<string>(directory.flatMap((group) => [...group.sections]));
  const groups = directory.map(({ id, label, sections }) => ({
    id, label, sections: available.filter((section) => sections.some((known) => known === section)),
  })).filter((group) => group.sections.length > 0);
  const other = available.filter((section) => !covered.has(section));
  return other.length > 0 ? [...groups, { id: 'other', label: 'Other settings', sections: other }] : groups;
}
