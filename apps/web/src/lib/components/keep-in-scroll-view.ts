// Scroll only the rail, never its ancestors or the document. In compact or
// mobile layouts the same markup can be in the normal flow instead.
export function keepInVerticalScrollView(container: HTMLElement, item: HTMLElement): (() => void) | undefined {
  const reveal = (): void => {
    if (container.scrollHeight <= container.clientHeight || !item.getClientRects().length
      || getComputedStyle(container).overflowY !== 'auto') return;
    const panel = container.getBoundingClientRect();
    const row = item.getBoundingClientRect();
    if (row.bottom > panel.bottom) container.scrollTop += row.bottom - panel.bottom + 8;
    else if (row.top < panel.top) container.scrollTop -= panel.top - row.top + 8;
  };
  reveal();

  if (typeof ResizeObserver === 'undefined') return;
  const observer = new ResizeObserver(reveal);
  observer.observe(container);
  return () => observer.disconnect();
}
