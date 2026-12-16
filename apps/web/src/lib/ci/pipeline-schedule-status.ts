import type { PipelineSchedule } from '$lib/api/ci-schedule';

export const pipelineScheduleStatusLabels = {
  not_run: 'No attempt yet',
  queued: 'Queued a run',
  already_queued: 'Previous scheduled run is still pending',
  administrator_unavailable: 'Schedule owner no longer has repository administration access',
  branch_unavailable: 'The branch or its protection could not be verified',
  approval_required: 'This revision requires deployment approval. Queue it manually as a parallel pipeline.',
  parallel_plan_incompatible: 'This revision does not contain a compatible version 2 pipeline for parallel jobs.',
  cache_required: 'Version 3 requires parallel jobs and job caches. Enable both in the schedule.',
  cache_plan_incompatible: 'Job caches require a version 3 pipeline with a cache key.',
  cache_variables: 'Job caches cannot run with managed CI/CD variables.',
  runner_unavailable: 'Scheduled parallel jobs require the shared Docker runner service.',
  queue_full: 'Pipeline queue is full',
} satisfies Record<NonNullable<PipelineSchedule['last_result']> | 'not_run', string>;
