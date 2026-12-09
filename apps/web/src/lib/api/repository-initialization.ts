export const repositoryLicenses = [
  { id: '', name: 'None' },
  { id: 'MIT', name: 'MIT License' },
  { id: 'Apache-2.0', name: 'Apache License 2.0' },
  { id: 'GPL-3.0-only', name: 'GNU GPL v3.0 only' },
] as const;

export type RepositoryLicense = (typeof repositoryLicenses)[number]['id'];

export interface RepositoryInitialization {
  initializeReadme: boolean;
  license: RepositoryLicense;
}
