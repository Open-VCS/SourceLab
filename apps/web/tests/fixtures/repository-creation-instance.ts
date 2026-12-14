// Keep the authenticated repository form tests behind the same loaded
// instance-policy boundary as the application header.
export const repositoryCreationInstance = {
  instanceInfo: {
    ready: true,
    readOnly: false,
    canCreateRepository: true,
    canMakeRepositoryPublic: true,
    defaultRepositoryVisibility: 'private',
  },
} as const;
