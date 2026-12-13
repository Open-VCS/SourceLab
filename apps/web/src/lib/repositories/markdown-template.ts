import { fetchBranchCatalog } from '$lib/api/branches';
import { fetchFile } from '$lib/api/lore';

const templatePath = {
  issue: 'ISSUE_TEMPLATE.md',
} as const;
const maxTemplateBytes = 16 * 1024;

/** A literal native document at the exact default-branch pin, never a
 * checkout fallback, user-supplied path, or a partial/binary preview. */
export async function fetchRepositoryMarkdownTemplate(
  repositoryId: string,
  kind: keyof typeof templatePath,
  signal: AbortSignal,
): Promise<string | undefined> {
  const catalog = await fetchBranchCatalog(repositoryId, '', signal);
  const revision = catalog.branches.find((branch) => branch.id === catalog.default_id)?.revision;
  if (!revision || /^0{64}$/.test(revision) || signal.aborted) return undefined;

  const path = templatePath[kind];
  const template = await fetchFile(repositoryId, path, revision, signal);
  const encodedBytes = new TextEncoder().encode(template.content).length;
  if (signal.aborted || template.path !== path || template.revision.toLowerCase() !== revision.toLowerCase() ||
    template.is_binary || template.truncated || (template.size !== undefined && template.size !== encodedBytes) ||
    !template.content.trim() || template.content.includes('\0') ||
    encodedBytes > maxTemplateBytes) return undefined;
  return template.content;
}
