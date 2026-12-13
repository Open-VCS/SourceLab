import { z } from 'zod';
import { ReadTimeoutError, readJsonWithDeadline } from './read-deadline';

const count = z.int().nonnegative();
const resourceUsageSchema = z.object({
  sampled_at: z.iso.datetime(),
  scope: z.enum(['linux_cgroup_v2', 'sourcelab_process', 'unavailable']),
  cpu_percent: z.number().nonnegative().nullable(),
  memory_bytes: count.nullable(),
  http_response_bytes_per_second: z.number().nonnegative().nullable(),
  memory_limit_bytes: count.nullable(),
  storage: z.object({
    capacity_bytes: count,
    used_bytes: count,
    available_bytes: count,
  }).nullable(),
});

const rankingSchema = z.object({
  eligible_count: count,
  measured_count: count,
  stale_count: count,
  top_repositories: z.array(z.object({
    id: z.string().min(1),
    slug: z.string().min(1),
    namespace: z.string().optional(),
    logical_bytes: count,
    measured_at: z.iso.datetime(),
    archived: z.boolean(),
  })).max(10),
});

const instanceStatsSchema = z.object({
  resource_usage: resourceUsageSchema.nullable(),
  repository_usage: rankingSchema,
  version: z.string(),
  sampled_at: z.iso.datetime(),
  users: count,
  admins: count,
  active_admins: count,
  suspended_users: count,
  teams: count,
  access_groups: count,
  repositories: count,
  public_repositories: count,
  private_repositories: count,
  archived_repositories: count,
  issues: count,
  open_issues: count,
  pull_requests: count,
  open_pull_requests: count,
  active_package_versions: count,
  package_payload_bytes: count,
  database: z.object({ backend: z.string() }),
  lore: z.object({
    status: z.enum(['available', 'not_configured']),
    version: z.string(),
  }),
});

export type InstanceStats = z.infer<typeof instanceStatsSchema>;

class InstanceStatsHTTPError extends Error {
  constructor(message: string, readonly status: number) {
    super(message);
  }
}

export function canRetryInstanceStats(error: unknown): boolean {
  return error instanceof ReadTimeoutError ||
    error instanceof TypeError ||
    (error instanceof InstanceStatsHTTPError && error.status >= 500);
}

export async function fetchInstanceStats(lifecycle?: AbortSignal): Promise<InstanceStats> {
  return instanceStatsSchema.parse(await readJsonWithDeadline(
    '/api/v1/admin/stats',
    {
      signal: lifecycle,
      errorLabel: 'Instance statistics API',
      createError: (message, _code, status) => new InstanceStatsHTTPError(message, status),
    },
    'SourceLab did not respond to the statistics request.',
  ));
}


const resourceStatsSchema = instanceStatsSchema.pick({ resource_usage: true });

export async function fetchInstanceResourceStats(lifecycle: AbortSignal): Promise<z.infer<typeof resourceStatsSchema>> {
  return resourceStatsSchema.parse(await readJsonWithDeadline(
    '/api/v1/admin/stats/resources',
    { signal: lifecycle, errorLabel: 'Instance resource statistics API' },
    'SourceLab did not respond to the resource statistics request.',
  ));
}
