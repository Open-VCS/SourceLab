import { getContext, setContext } from 'svelte';
import { fetchRepositoryByOwnerAndSlug, type Repository } from '$lib/api/repos';
import { fetchRepositoryPermissions, type RepositoryPermissions } from '$lib/api/settings';
import { authState } from '$lib/auth.svelte';

const key = Symbol('repository workspace');

type Details = Pick<Repository, 'id' | 'archived' | 'issues_enabled' | 'pulls_enabled' | 'visibility' | 'description'>;

export function createRepositoryWorkspace() {
  let routeKey = '';
  let repoRequest: Promise<Repository> | undefined;
  let accessKey = '';
  let accessRequest: Promise<RepositoryPermissions> | undefined;
  let details = $state<Details>();
  let openIssues = $state<{ repositoryId: string; count: number }>();

  function identity() {
    return authState.isAuthenticated ? authState.user?.id ?? 'signed-in' : 'anonymous';
  }

  return {
    repository(owner: string, slug: string): Promise<Repository> {
      const scope = JSON.stringify([identity(), owner, slug]);
      if (scope !== routeKey) {
        routeKey = scope;
        repoRequest = undefined;
        accessRequest = undefined;
        details = undefined;
        openIssues = undefined;
      }
      if (!repoRequest) {
        const pending = fetchRepositoryByOwnerAndSlug(owner, slug).catch((cause: unknown) => {
          if (repoRequest === pending) repoRequest = undefined;
          throw cause;
        });
        repoRequest = pending;
      }
      return repoRequest.then((repository) => {
        const current = details;
        return current?.id === repository.id ? { ...repository, ...current } : repository;
      });
    },
    permissions(repositoryId: string): Promise<RepositoryPermissions> {
      const scope = JSON.stringify([identity(), repositoryId]);
      if (!accessRequest || accessKey !== scope) {
        accessKey = scope;
        const pending = Promise.resolve().then(() => fetchRepositoryPermissions(repositoryId)).catch((cause: unknown) => {
          if (accessRequest === pending) accessRequest = undefined;
          throw cause;
        });
        accessRequest = pending;
      }
      return accessRequest.then((permissions) => {
        const current = details;
        return current?.id === repositoryId
          ? {
              ...permissions,
              archived: current.archived,
              issues_enabled: current.issues_enabled,
              pulls_enabled: current.pulls_enabled,
              can_create_issue: permissions.can_create_issue && current.issues_enabled && !current.archived,
              can_write: permissions.can_write && !current.archived,
            }
          : permissions;
      });
    },
    reportSettings(value: Details) {
      if (details?.id !== value.id || details.archived !== value.archived || details.issues_enabled !== value.issues_enabled || details.pulls_enabled !== value.pulls_enabled) accessRequest = undefined;
      details = {
        id: value.id,
        archived: value.archived,
        issues_enabled: value.issues_enabled,
        pulls_enabled: value.pulls_enabled,
        visibility: value.visibility,
        description: value.description,
      };
    },
    reportOpenIssueCount(repositoryId: string, count: number) {
      openIssues = { repositoryId, count };
    },
    openIssueCount(repositoryId: string) {
      return openIssues?.repositoryId === repositoryId ? openIssues.count : undefined;
    },
    get settings() {
      return details;
    },
  };
}

export function provideRepositoryWorkspace() {
  return setContext(key, createRepositoryWorkspace());
}

export function useRepositoryWorkspace() {
  return getContext<ReturnType<typeof createRepositoryWorkspace> | undefined>(key) ?? createRepositoryWorkspace();
}
