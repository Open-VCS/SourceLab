import { tick } from 'svelte';
import { on } from 'svelte/events';

// Account and Create are action menus. Primary navigation is a disclosure:
// its links stay in the normal tab order instead of using menuitem keys.
export class HeaderMenu {
  open = $state(false);
  trigger = $state<HTMLButtonElement>();
  panel = $state<HTMLDivElement>();

  constructor() {
    $effect(() => {
      if (!this.open) return;
      const outside = (event: Event) => {
        const target = event.target;
        if (target instanceof Node && !this.trigger?.contains(target) && !this.panel?.contains(target)) {
          this.close();
        }
      };
      const cleanup = [
        on(window, 'click', outside),
        on(window, 'focusin', outside),
        on(window, 'keydown', (event) => {
          if (event.key === 'Escape' && !event.defaultPrevented) {
            event.preventDefault();
            this.close(true);
          }
        }),
      ];
      return () => { for (const remove of cleanup) remove(); };
    });
  }

  close(returnFocus = false): void {
    this.open = false;
    if (returnFocus) this.trigger?.focus({ preventScroll: true });
  }

  toggle = (): void => {
    if (this.open) this.close();
    else void this.show();
  };

  triggerKeydown = (event: KeyboardEvent): void => {
    if (event.key !== 'ArrowDown' && event.key !== 'ArrowUp') return;
    event.preventDefault();
    void this.show(event.key === 'ArrowUp');
  };

  private async show(last = false): Promise<void> {
    this.open = true;
    await tick();
    if (this.open) this.focusItem(last ? 'End' : 'Home');
  }

  menuKeydown = (event: KeyboardEvent): void => {
    const key = event.key;
    if (key === 'Tab') {
      // Start native Tab / Shift+Tab on the trigger so one keystroke exits the menu.
      this.close(true);
    } else if (key === 'ArrowDown' || key === 'ArrowUp' || key === 'Home' || key === 'End') {
      event.preventDefault();
      this.focusItem(key);
    }
  };

  private focusItem(key: 'ArrowDown' | 'ArrowUp' | 'Home' | 'End'): void {
    if (!this.panel) return;
    // Permissions and the asynchronously loaded team roster can change this list.
    const items = Array.from(this.panel.querySelectorAll<HTMLElement>('[role="menuitem"]'));
    if (!items.length) return;
    const current = items.findIndex((item) => item === document.activeElement);
    const indexes = { Home: 0, End: -1, ArrowDown: current + 1, ArrowUp: current < 0 ? -1 : current - 1 };
    const item = items.at(indexes[key] % items.length);
    if (!item) return;
    item.focus({ preventScroll: true });
    const panel = this.panel.getBoundingClientRect();
    const row = item.getBoundingClientRect();
    if (row.bottom > panel.bottom) this.panel.scrollTop += row.bottom - panel.bottom + 4;
    else if (row.top < panel.top) this.panel.scrollTop -= panel.top - row.top + 4;
  }
}
