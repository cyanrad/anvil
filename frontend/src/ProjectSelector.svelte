<script lang="ts">
  import { tick } from 'svelte';
  import type { Project } from '../bindings/cardivore/internal/store/models.js';
  import { searchProjects } from './projectSearch.js';

  let {
    projects,
    selectedProjectId,
    open = false,
    inline = false,
    horizontal = false,
    onSelect,
    onReturnFocus,
  }: {
    projects: Project[];
    selectedProjectId: string | null;
    open?: boolean;
    inline?: boolean;
    horizontal?: boolean;
    onSelect: (project: Project) => void;
    onReturnFocus?: () => void;
  } = $props();

  let dropdownOpen = $state(false);
  let query = $state('');
  let shellEl: HTMLDivElement | undefined = $state();
  let inputEl: HTMLInputElement | undefined = $state();

  const selectedProject = $derived(
    projects.find((p) => p.id === selectedProjectId) ?? projects[0] ?? null,
  );
  const selectableProjects = $derived(
    projects.filter((p) => p.id !== selectedProject?.id),
  );
  const suggestions = $derived(searchProjects(selectableProjects, query, 4));

  // Collapse suggestions and clear filter when the prompt composer loses focus.
  $effect(() => {
    if (!open) {
      dropdownOpen = false;
      query = '';
    }
  });

  const openDropdown = async (): Promise<void> => {
    dropdownOpen = true;
    query = '';
    await tick();
    inputEl?.focus();
  };

  const closeDropdown = (): void => {
    dropdownOpen = false;
    query = '';
    onReturnFocus?.();
  };

  const choose = (project: Project): void => {
    onSelect(project);
    closeDropdown();
  };

  const handleKeydown = (e: KeyboardEvent): void => {
    if (e.key === 'Escape') {
      e.preventDefault();
      closeDropdown();
    } else if (e.key === 'Enter' && suggestions.length > 0) {
      e.preventDefault();
      choose(suggestions[0]);
    }
  };

  const handleWindowMouseDown = (e: MouseEvent): void => {
    if (dropdownOpen && shellEl && !shellEl.contains(e.target as Node)) {
      dropdownOpen = false;
      query = '';
    }
  };
</script>

<svelte:window onmousedown={handleWindowMouseDown} />

<div class="selector-shell" class:open class:inline class:horizontal aria-hidden={!open} bind:this={shellEl}>
  {#if dropdownOpen}
    <input
      bind:this={inputEl}
      bind:value={query}
      type="text"
      class="etched-pill pill-input"
      placeholder={selectedProject?.name ?? 'Select project'}
      aria-label="Search projects"
      onkeydown={handleKeydown}
    />
  {:else}
    <button
      type="button"
      class="etched-pill pill-btn"
      aria-haspopup="listbox"
      aria-expanded={dropdownOpen}
      tabindex={open ? 0 : -1}
      onmousedown={(e) => e.preventDefault()}
      onclick={openDropdown}
    >
      <span class="pill-label">{selectedProject?.name ?? 'Select project'}</span>
    </button>
  {/if}

  {#if open && dropdownOpen}
    <div class="etched-list" role="listbox" aria-label="Projects">
      {#each suggestions as project, i (project.id)}
        <button
          type="button"
          class="etched-item"
          class:selected={project.id === selectedProject?.id}
          style="--i: {i}"
          role="option"
          aria-selected={project.id === selectedProject?.id}
          onmousedown={(e) => e.preventDefault()}
          onclick={() => choose(project)}
        >
          <span class="socket-dot" aria-hidden="true"></span>
          <span class="item-name">{project.name}</span>
        </button>
      {:else}
        <span class="empty">{selectableProjects.length === 0 ? 'No other projects' : 'No matching projects'}</span>
      {/each}
    </div>
  {/if}
</div>

<style>
  /* Out of flow below .composer so opening the selector never shifts the title or textbox. */
  .selector-shell {
    position: absolute;
    top: calc(100% + 10px);
    left: 0;
    z-index: 20;
    pointer-events: none;
  }

  .selector-shell.open {
    pointer-events: auto;
  }

  .selector-shell.inline {
    position: relative;
    top: auto;
    left: auto;
    display: inline-flex;
    align-items: center;
    gap: 14px;
  }

  /* Backgroundless etched trigger/input; carves left-to-right at 1:1 scale without a box. */
  .etched-pill {
    width: auto;
    height: auto;
    padding: 2px 4px;
    border-radius: 0;
    background: transparent;
    border: none;
    box-shadow: none;
    color: #a1a1aa;
    font-size: 13px;
    font-weight: 500;
    letter-spacing: 0.01em;
    text-shadow:
      0 -1px 0 rgba(0, 0, 0, 0.95),
      0 0.75px 0 rgba(255, 255, 255, 0.13);
    opacity: 0;
    clip-path: inset(-12px 100% -12px -12px);
    transition:
      clip-path 240ms cubic-bezier(0.22, 1, 0.36, 1),
      opacity 180ms ease,
      color 160ms ease,
      text-shadow 160ms ease;
  }

  .selector-shell.open .etched-pill {
    opacity: 1;
    clip-path: inset(-12px -12px -12px -12px);
  }

  .selector-shell.horizontal .etched-pill {
    padding: 2px 0;
    clip-path: none;
  }

  .pill-btn {
    display: flex;
    align-items: center;
    cursor: pointer;
  }

  .pill-btn:is(:hover, :focus-visible) {
    outline: none;
    color: #e4e4e7;
    text-shadow:
      0 0 3px rgba(228, 228, 231, 0.32),
      0 0 7px rgba(161, 161, 170, 0.16);
  }

  .pill-label {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .pill-input {
    display: block;
    width: 140px;
    color: #e4e4e7;
    caret-color: #e4e4e7;
    text-shadow: none;
    outline: none;
  }

  .pill-input::placeholder {
    color: #52525b;
  }

  /* Boxless suggestions etched straight onto the zinc-900 metal panel. */
  .etched-list {
    position: absolute;
    top: calc(100% + 10px);
    left: 4px;
    min-width: 180px;
    max-width: 300px;
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    gap: 8px;
  }

  .selector-shell.horizontal .etched-list {
    position: relative;
    top: auto;
    left: auto;
    min-width: 0;
    max-width: none;
    flex-direction: row;
    align-items: center;
    flex-wrap: wrap;
    gap: 14px;
  }

  .etched-item {
    max-width: 100%;
    padding: 1px 0;
    border: none;
    background: transparent;
    display: inline-flex;
    align-items: center;
    gap: 8px;
    cursor: pointer;
    font-size: 13px;
    font-weight: 500;
    letter-spacing: 0.01em;
    color: #46464f;
    text-shadow:
      0 -1px 0 rgba(0, 0, 0, 0.95),
      0 0.75px 0 rgba(255, 255, 255, 0.13);
    user-select: none;
    opacity: 0;
    /* End inset at -12px so hover LED glow around the dot and text is never clipped into a rectangle. */
    clip-path: inset(-12px 100% -12px -12px);
    animation: etch-in 240ms cubic-bezier(0.22, 1, 0.36, 1) calc(var(--i) * 45ms) forwards;
    transition: color 160ms ease, text-shadow 160ms ease;
  }

  @keyframes etch-in {
    from {
      opacity: 0;
      clip-path: inset(-12px 100% -12px -12px);
    }
    to {
      opacity: 1;
      clip-path: inset(-12px -12px -12px -12px);
    }
  }

  .etched-item:focus-visible {
    outline: none;
  }

  .socket-dot {
    width: 5px;
    height: 5px;
    flex: 0 0 auto;
    border-radius: 50%;
    background: #101013;
    box-shadow:
      inset 0 1px 1px rgba(0, 0, 0, 0.9),
      0 0.75px 0 rgba(255, 255, 255, 0.11);
    transition: background-color 160ms ease, box-shadow 160ms ease;
  }

  .etched-item.selected {
    color: #71717a;
  }

  .etched-item.selected .socket-dot {
    background: #a1a1aa;
    box-shadow: 0 0 4px rgba(212, 212, 216, 0.45);
  }

  /* Subtle white-grey highlight when hovered or focused. */
  .etched-item:is(:hover, :focus-visible) {
    color: #e4e4e7;
    text-shadow:
      0 0 3px rgba(228, 228, 231, 0.32),
      0 0 7px rgba(161, 161, 170, 0.16);
  }

  .etched-item:is(:hover, :focus-visible) .socket-dot {
    background: #e4e4e7;
    box-shadow:
      0 0 3px rgba(228, 228, 231, 0.52),
      0 0 6px rgba(161, 161, 170, 0.24);
  }

  .item-name {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .empty {
    font-size: 12px;
    color: #46464f;
    text-shadow:
      0 -1px 0 rgba(0, 0, 0, 0.95),
      0 0.75px 0 rgba(255, 255, 255, 0.11);
    user-select: none;
    animation: etch-in 240ms cubic-bezier(0.22, 1, 0.36, 1) forwards;
  }
</style>
