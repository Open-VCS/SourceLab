import { fetchMarkdownEmbedPolicy, type MarkdownEmbedPolicy } from '$lib/api/markdown-embeds';

const closed: MarkdownEmbedPolicy = { youtube: false, figma: false };
let current = $state(closed);
let expires = 0;
let pending: AbortController | undefined;

export function markdownEmbedEnabled(provider: keyof MarkdownEmbedPolicy): boolean {
  return current[provider];
}

/** Coalesce reads across all the rendered Markdown panes. Revalidate whenever
 * navigating to Markdown after the short freshness window. The server checks
 * every player open even if a stale tab still shows a Load button. */
export function refreshMarkdownEmbedPolicy(force = false): void {
  if (!force && (pending || Date.now() < expires)) return;
  pending?.abort();
  const controller = new AbortController();
  pending = controller;
  const settle = () => {
    if (pending === controller) {
      pending = undefined;
      expires = Date.now() + 15_000;
    }
  };
  const timeout = setTimeout(() => {
    controller.abort();
    if (pending === controller) current = closed;
    settle();
  }, 5000);
  void fetchMarkdownEmbedPolicy(controller.signal).then((value) => {
    if (pending === controller && !controller.signal.aborted) current = value;
  }).catch(() => {
    if (pending === controller) current = closed;
  }).finally(() => {
    clearTimeout(timeout);
    settle();
  });
}
