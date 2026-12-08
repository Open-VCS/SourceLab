import { fetchInstanceInfo, type InstanceInfo } from './api/instance-info';

const fallback: InstanceInfo = {
  name: 'SourceLab',
  allow_public_registration: true,
  default_repository_visibility: 'private',
};
let current = $state(fallback);
let requestSequence = 0;

export const instanceInfo = {
  get iconURL(): string | undefined {
    return current.icon_url;
  },
  get name(): string {
    return current.name;
  },
  get allowPublicRegistration(): boolean {
    return current.allow_public_registration;
  },
  get defaultRepositoryVisibility(): 'public' | 'private' {
    return current.default_repository_visibility;
  },
};

export async function refreshInstanceInfo(): Promise<void> {
  const sequence = ++requestSequence;
  try {
    const result = await fetchInstanceInfo();
    if (sequence === requestSequence) current = result;
  } catch {
    // An older backend (including an offline app shell) preserves the original
    // brand and controls. A transient error never discards a successful read.
  }
}
