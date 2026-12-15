import { z } from 'zod';
import { isPipelinePin } from './ci-pool';
import { readJsonWithDeadline } from './read-deadline';
import { repositoryEndpoint } from './repository-endpoint';

const name = z.string().regex(/^[a-zA-Z][a-zA-Z0-9_-]{0,31}$/);
const label = z.union([name, z.literal('')]);
const schema = z.object({
  branch_id: z.string(),
  revision: z.string(),
  version: z.union([z.literal(1), z.literal(2), z.literal(3)]),
  approval_plan_sha256: z.string().regex(/^[a-f0-9]{64}$/).optional(),
  jobs: z.array(z.object({
    name: label,
    stage: label,
    needs: z.array(name).max(15),
    requires_approval: z.boolean().optional(),
    step_count: z.int().min(1).max(16),
    cache_enabled: z.boolean().optional(),
  })).min(1).max(16),
});

export type CIPipelinePlan = z.infer<typeof schema>;

export async function getCIPipelinePlan(repo: string, branch: string, pin: string, signal: AbortSignal): Promise<CIPipelinePlan> {
  if (!isPipelinePin({ branch, pin })) throw new Error('Choose an exact Lore branch and revision.');
  const url = `${repositoryEndpoint(repo, 'ci-pipeline-plan')}?${new URLSearchParams({ branch, revision: pin })}`;
  const result = schema.parse(await readJsonWithDeadline(url, { signal }, 'SourceLab did not respond to the pipeline plan request.'));
  if (result.branch_id !== branch || result.revision !== pin) throw new Error('The pipeline plan did not match the selected Lore revision.');
  return result;
}
