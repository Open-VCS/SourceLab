import { fetchInstanceInfo, type InstanceInfo } from './api/instance-info';
import { authState } from './auth.svelte';

const fallback: InstanceInfo = {
  name: 'SourceLab',
  minimum_password_length: 12,
  allow_public_registration: true,
  allow_invitation_registration: false,
  allow_user_repository_creation: true,
  allow_user_public_visibility: true,
  allow_user_team_creation: true,
  allow_user_access_group_creation: true,
  default_repository_visibility: 'private',
};
let current = $state(fallback);
let requestSequence = 0;

export const instanceInfo = {
  get readOnly(): boolean { return current.read_only === true; },
  get webPolicyRequired(): boolean { return current.web_policy_required === true; },
  get webPolicyPublished(): boolean { return current.web_policy_published === true; },
  get iconURL(): string | undefined {
    return current.icon_url;
  },
  get name(): string {
    return current.name;
  },
  get minimumPasswordLength(): number {
    return current.minimum_password_length;
  },
  get allowPublicRegistration(): boolean {
    return current.allow_public_registration;
  },
  get allowInvitationRegistration(): boolean {
    return current.allow_invitation_registration;
  },
  get canStartRegistration(): boolean {
    return current.allow_public_registration || current.allow_invitation_registration;
  },
  get canCreateRepository(): boolean {
    return !current.read_only && (current.allow_user_repository_creation || authState.isAdmin);
  },
  get canCreateTeam(): boolean {
    return !current.read_only && (current.allow_user_team_creation || authState.isAdmin);
  },
  get canCreateAccessGroup(): boolean {
    return !current.read_only && (current.allow_user_access_group_creation || authState.isAdmin);
  },
  get canMakeRepositoryPublic(): boolean {
    return !current.read_only && (current.allow_user_public_visibility || authState.isAdmin);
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
