// Native dialogs receive backdrop events on the dialog itself, so the target
// alone cannot distinguish a click on the backdrop from one on the padding.
export function dismissOnBackdrop(node: HTMLElement, onDismiss?: () => void) {
  const dialog = node instanceof HTMLDialogElement ? node : undefined;
  let startedOnBackdrop = false;

  function hitsBackdrop(event: MouseEvent) {
    if (event.target !== node) return false;
    if (!dialog) return true;
    if (!dialog.open) return false;
    const { left, right, top, bottom } = dialog.getBoundingClientRect();
    return event.clientX < left || event.clientX >= right
      || event.clientY < top || event.clientY >= bottom;
  }

  function onPointerDown(event: PointerEvent) {
    startedOnBackdrop = event.isPrimary && event.button === 0 && hitsBackdrop(event);
  }

  function reset() {
    startedOnBackdrop = false;
  }

  function onClick(event: MouseEvent) {
    const dismiss = startedOnBackdrop && event.button === 0 && hitsBackdrop(event);
    reset();
    if (!dismiss) return;

    if (onDismiss) {
      onDismiss();
    } else if (dialog) {
      // The same cancel event as Escape lets a pending form veto dismissal.
      if (typeof dialog.requestClose === 'function') {
        dialog.requestClose();
      } else if (dialog.dispatchEvent(new Event('cancel', { cancelable: true }))) {
        dialog.close();
      }
    }
  }

  node.addEventListener('pointerdown', onPointerDown);
  node.addEventListener('pointercancel', reset);
  node.addEventListener('click', onClick);
  return {
    destroy() {
      node.removeEventListener('pointerdown', onPointerDown);
      node.removeEventListener('pointercancel', reset);
      node.removeEventListener('click', onClick);
    },
  };
}
