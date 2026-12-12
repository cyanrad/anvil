// Svelte action for search/filter inputs: Escape clears the query and drops focus.
// Clearing dispatches a synthetic `input` event so both `bind:value` and `oninput` handlers update.
export function clearOnEscape(node: HTMLInputElement): { destroy: () => void } {
  const handleKeydown = (e: KeyboardEvent): void => {
    if (e.key !== 'Escape' || e.isComposing) return;
    // Keep page-level Escape handlers (modals, confirmations) from also reacting.
    e.preventDefault();
    e.stopPropagation();
    if (node.value !== '') {
      node.value = '';
      node.dispatchEvent(new Event('input', { bubbles: true }));
    }
    node.blur();
  };
  node.addEventListener('keydown', handleKeydown);
  return { destroy: () => node.removeEventListener('keydown', handleKeydown) };
}
