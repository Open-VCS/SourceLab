// Apply feedback only on subsequent state changes. Initial API hydration and
// server-rendered values should never look like a successful user action.
export function feedback(
  node: HTMLElement,
  value: boolean | number | undefined,
) {
  if (typeof value === 'number') node.dataset.counter = '';
  const clearCounter = () => {
    if (typeof value === 'number') delete node.dataset.change;
  };
  node.addEventListener('animationend', clearCounter);
  return {
    destroy() {
      node.removeEventListener('animationend', clearCounter);
    },
    update(next: typeof value) {
      if (value === next) return;
      if (typeof next === 'number' && typeof value === 'number') {
        node.dataset.change = next > value ? 'increase' : 'decrease';
      } else if (typeof value === 'boolean') {
        node.dataset.change = next ? 'on' : 'off';
      }
      value = next;
    },
  };
}
