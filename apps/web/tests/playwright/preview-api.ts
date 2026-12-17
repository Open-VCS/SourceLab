// Shared responses for incidental UI bootstrap calls. Tests supply their own
// page routes for the endpoint or behavior being exercised.
const emptyPage = { items: [], next_offset: null };
export const previewCatalog = (enabled: readonly string[]) => ({
  markdown_extensions: [],
  plugins: ['raster', 'media', 'glb', 'unreal'].map((id) => ({
    id, name: id, description: id, enabled: enabled.includes(id),
  })),
});
const shell = {
  '/api/v1/instance': { landing_mode: 'product_showcase', name: 'SourceLab', default_repository_visibility: 'private', allow_public_registration: true },
  '/api/v1/instance/announcements': [],
  '/api/v1/instance/registration-welcome': { markdown: '' },
  '/api/v1/auth/oidc': { enabled: false, linked: false },
  '/api/v1/auth/passkeys/status': { enabled: false },
  '/api/v1/auth/passkeys': { items: [] },
  '/api/v1/auth/totp': { enabled: false, enrollment_available: false },
  '/api/v1/auth/lore-tokens': [],
  '/api/v1/auth/credentials': { has_local_password: true, requires_factor: false },
  '/api/v1/auth/email-verification': { available: false, verified: false, pending: false, reason: 'This instance has not enabled email verification.' },
  '/api/v1/teams': [],
  '/api/v1/user/work/email-notification-preferences': { issue_opened: false, verified: false, can_enable: false, can_disable: true, reason: 'Email notifications are disabled by the deployment operator.' },
  '/api/v1/user/work/notification-preferences': { enabled: { issues: true, pull_requests: true, reviews: true } },
  '/api/v1/user/work/todos': { ...emptyPage, total: 0 },
  '/api/v1/user/work/items': { ...emptyPage, counts: {} },
  '/api/v1/user/work/activity': emptyPage,
  '/api/v1/user/work/access': emptyPage,
  '/api/v1/preview-plugins': previewCatalog(['raster']),
};

const repoSidebar = {
  'open-counts': { open_issues: 0, open_pull_requests: 0 },
  watch: { watching: false, count: 0 },
  star: { starred: false, count: 0 },
  packages: { packages: [], total: 0, can_publish: false, max_file_bytes: 8388608 },
  releases: { releases: [], total: 0, can_publish: false, can_edit: false },
  'custom-properties': { revision: '0'.repeat(64), properties: [] },
  branches: { branches: [] },
  'ci-runners': [],
  'branch-catalog': { branches: [], default_id: '', can_publish: false },
};

const reviewSidebar = {
  'review-threads': { ...emptyPage, can_comment: false },
  'reviewed-files': { reviewed: [], can_mark: false },
  'review-drafts': { items: [], can_save: false, can_comment: false, can_review: false },
};

type Reply = { status?: number; json?: unknown };
const id = '[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}';
const repositoryResource = new RegExp(`^/api/v1/repos/${id}/([^/]+)$`, 'i');
const subIssueResource = new RegExp(`^/api/v1/repos/${id}/issues/${id}/sub-issues$`, 'i');
const issueFieldsResource = new RegExp(`^/api/v1/repos/${id}/issues/${id}/fields$`, 'i');
const dependencyResource = new RegExp(`^/api/v1/repos/${id}/issues/${id}/dependencies$`, 'i');
const duplicateResource = new RegExp(`^/api/v1/repos/${id}/issues/${id}/duplicates$`, 'i');
const teamAccessGroups = new RegExp(`^/api/v1/teams/${id}/access-groups$`, 'i');
const reviewResource = new RegExp(`^/api/v1/user/work/pulls/${id}/([^/]+)$`, 'i');
const pullResource = new RegExp(`^/api/v1/repos/${id}/pulls/${id}/(conflicts|source-status)$`, 'i');

export function previewResponse(method: string, url: URL, postData?: () => unknown): Reply | undefined {
  const path = url.pathname;
  if (method === 'POST' && path === '/api/v1/user/work/recent') {
    // The dashboard records visits in the background. Only this specific
    // mutation, with the production request shape, is modeled by default.
    const visit = postData?.();
    if (visit && typeof visit === 'object' && 'kind' in visit && 'id' in visit &&
        ['repository', 'issue', 'pull'].some((kind) => kind === visit.kind) &&
        typeof visit.id === 'string' && new RegExp(`^${id}$`, 'i').test(visit.id)) return { status: 204 };
  }
  if (method !== 'GET') return undefined;
  if (path === '/api/v1/auth/me') return { status: 401, json: { error: 'Not signed in' } };
  if (Object.hasOwn(shell, path)) return { json: shell[path as keyof typeof shell] };

  const [, resource] = repositoryResource.exec(path) ?? [];
  if (resource) {
    if (Object.hasOwn(repoSidebar, resource)) return { json: repoSidebar[resource as keyof typeof repoSidebar] };
    if (resource === 'readme') return { status: 404, json: { error: 'README not found' } };
    const revision = url.searchParams.get('revision');
    if (revision && /^[a-f\d]{64}$/.test(revision)) {
      if (resource === 'last-changes') return { json: { revision, changes: [], complete: true } };
      if (resource === 'languages') return { json: { revision, bytes: 0, groups: [] } };
      if (resource === 'revision-statuses') return { json: { revision, items: [] } };
    }
  }
  if (issueFieldsResource.test(path)) return { json: { fields: [], can_edit: false, restriction: '' } };
  if (subIssueResource.test(path)) return { json: { parent: null, children: [], can_edit: false, limit: 100 } };
  if (dependencyResource.test(path)) return { json: { blocked_by: [], blocks: [], can_edit: false, limit: 100 } };
  if (duplicateResource.test(path)) {
    return { json: { canonical: null, duplicates: { items: [], total: 0, page: 1, per_page: 20, total_pages: 0 }, can_edit: false } };
  }
  if (teamAccessGroups.test(path)) return { json: { access_groups: [], repositories: [] } };
  const [, review] = reviewResource.exec(path) ?? [];
  if (review && Object.hasOwn(reviewSidebar, review)) return { json: reviewSidebar[review as keyof typeof reviewSidebar] };

  const [, observation] = pullResource.exec(path) ?? [];
  if (observation === 'source-status') return { json: { state: 'not_applicable' } };
  if (observation === 'conflicts') {
    return { json: { state: 'unavailable', base_revision: '', head_revision: '', count: 0, paths: [], detail: '' } };
  }
  return undefined;
}
