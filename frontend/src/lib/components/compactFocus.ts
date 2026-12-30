// compactFocus keeps keyboard navigation inside a small-screen dialog.
export function compactFocus(panel: HTMLElement, close: () => void) {
  if (!window.matchMedia('(max-width: 900px)').matches) return;
  const previous = document.activeElement;
  panel.focus({ preventScroll: true });

  function handleKey(event: KeyboardEvent) {
    if (event.defaultPrevented) return;
    if (event.key === 'Escape') {
      event.stopImmediatePropagation();
      close();
      return;
    }
    if (event.key !== 'Tab') return;
    const items = Array.from(panel.querySelectorAll<HTMLElement>(
      'button, a[href], input, select, textarea, [tabindex]'
    )).filter(item => item.tabIndex >= 0 && !item.matches(':disabled') && item.getClientRects().length);
    const first = items[0];
    const last = items[items.length - 1];
    if (!first || document.activeElement === panel || document.activeElement === (event.shiftKey ? first : last)) {
      event.preventDefault();
      (event.shiftKey ? last : first)?.focus();
    }
  }

  panel.addEventListener('keydown', handleKey);
  return {
    destroy() {
      panel.removeEventListener('keydown', handleKey);
      if (previous instanceof HTMLElement) previous.focus({ preventScroll: true });
    },
  };
}
