<script lang="ts">
  import {
    DeleteProject,
    OpenProjectFolder,
    RenameProject,
    UpdateProject,
  } from '../bindings/steel/internal/store/store.js';
  import { ProjectStatus, type Project } from '../bindings/steel/internal/store/models.js';
  import { PROJECT_STATUS_COLUMNS, normalizeProjectStatus } from './projectMeta.js';
  import { clearOnEscape } from './searchInput.js';

  let {
    projects,
    selectedProjectId,
    picking = false,
    onOpenProject,
    onOpenProjectTasks,
    onAddProject,
    onProjectUpdated,
    onProjectDeleted,
  }: {
    projects: Project[];
    selectedProjectId: string | null;
    picking?: boolean;
    onOpenProject: (project: Project) => void;
    onOpenProjectTasks: (project: Project) => void;
    onAddProject: (status?: ProjectStatus) => void;
    onProjectUpdated: (project: Project) => void;
    onProjectDeleted: (projectId: string) => void;
  } = $props();

  let filterText = $state('');
  let searchInputEl: HTMLInputElement | undefined = $state();
  let draggedId = $state<string | null>(null);
  let dropColumn = $state<ProjectStatus | null>(null);
  let error = $state('');
  let optimisticStatuses = $state<Record<string, ProjectStatus>>({});
  let renameTarget = $state<Project | null>(null);
  let renameDraft = $state('');
  let renameError = $state('');
  let renaming = $state(false);
  const canRename = $derived(!renaming && !!renameDraft.trim() && renameDraft.trim() !== renameTarget?.name);
  let pendingDelete = $state<Project | null>(null);
  let deleting = $state(false);
  let deleteBackdropPointerDown = false;

  const filteredProjects = $derived.by(() => {
    const q = filterText.trim().toLowerCase();
    if (!q) return projects;
    return projects.filter(
      (p) =>
        p.name.toLowerCase().includes(q) ||
        p.folder.toLowerCase().includes(q) ||
        (p.description ?? '').toLowerCase().includes(q),
    );
  });

  const effectiveStatus = (project: Project): ProjectStatus =>
    optimisticStatuses[project.id] ?? normalizeProjectStatus(project.status);

  const projectsByStatus = (status: ProjectStatus): Project[] =>
    filteredProjects.filter((p) => effectiveStatus(p) === status);

  const handleKeydown = (e: KeyboardEvent): void => {
    if (renameTarget) return;
    if (e.key === 'Escape' && pendingDelete && !deleting) {
      e.preventDefault();
      pendingDelete = null;
      return;
    }
    if ((e.ctrlKey || e.metaKey) && !e.altKey && !e.shiftKey && e.key.toLowerCase() === 'f') {
      if (pendingDelete) return;
      e.preventDefault();
      searchInputEl?.focus();
      searchInputEl?.select();
      return;
    }
    if ((e.ctrlKey || e.metaKey) && !e.altKey && !e.shiftKey && e.key.toLowerCase() === 'n') {
      if (picking || pendingDelete) return;
      e.preventDefault();
      onAddProject(ProjectStatus.ProjectStatusIndefinite);
    }
  };

  const handleOpenFolder = async (e: MouseEvent, project: Project): Promise<void> => {
    e.stopPropagation();
    error = '';
    try {
      await OpenProjectFolder(project.id);
    } catch (err) {
      error = err instanceof Error ? err.message : String(err);
    }
  };

  const startRename = (project: Project): void => {
    if (optimisticStatuses[project.id]) return;
    error = '';
    renameError = '';
    renameDraft = project.name;
    renameTarget = project;
  };

  const showRename = (dialog: HTMLDialogElement): void => {
    dialog.showModal();
    dialog.querySelector('input')?.select();
  };

  const saveRename = async (event: SubmitEvent): Promise<void> => {
    event.preventDefault();
    if (!renameTarget || !canRename) return;
    const form = event.currentTarget as HTMLFormElement;
    renaming = true;
    renameError = '';
    try {
      const updated = await RenameProject(renameTarget.id, renameDraft.trim());
      onProjectUpdated(updated);
      form.closest('dialog')?.close();
    } catch (err) {
      renameError = err instanceof Error ? err.message : String(err);
    } finally {
      renaming = false;
    }
  };

  const requestDelete = (e: MouseEvent, project: Project): void => {
    e.stopPropagation();
    error = '';
    pendingDelete = project;
  };

  const confirmDelete = async (): Promise<void> => {
    const target = pendingDelete;
    if (!target || deleting) return;
    deleting = true;
    error = '';
    try {
      await DeleteProject(target.id);
      pendingDelete = null;
      onProjectDeleted(target.id);
    } catch (err) {
      error = err instanceof Error ? err.message : String(err);
    } finally {
      deleting = false;
    }
  };

  const handleDragStart = (e: DragEvent, project: Project): void => {
    draggedId = project.id;
    e.dataTransfer?.setData('text/plain', project.id);
    if (e.dataTransfer) e.dataTransfer.effectAllowed = 'move';
  };

  const handleDragEnd = (): void => {
    draggedId = null;
    dropColumn = null;
  };

  const handleDrop = async (e: DragEvent, targetStatus: ProjectStatus): Promise<void> => {
    e.preventDefault();
    const id = draggedId ?? e.dataTransfer?.getData('text/plain') ?? null;
    draggedId = null;
    dropColumn = null;
    if (!id) return;

    const current = projects.find((p) => p.id === id);
    if (!current || effectiveStatus(current) === targetStatus) return;

    error = '';
    optimisticStatuses = { ...optimisticStatuses, [current.id]: targetStatus };
    try {
      const updated = await UpdateProject(current.id, {
        name: current.name,
        folder: current.folder,
        status: targetStatus,
        description: current.description ?? '',
        documentation: current.documentation ?? '',
        context: current.context ?? '',
      });
      const next = { ...optimisticStatuses };
      delete next[current.id];
      optimisticStatuses = next;
      onProjectUpdated(updated);
    } catch (err) {
      const next = { ...optimisticStatuses };
      delete next[current.id];
      optimisticStatuses = next;
      error = err instanceof Error ? err.message : String(err);
    }
  };
</script>

<svelte:window onkeydown={handleKeydown} />

<main class="projects-view">
  <div class="board-header">
    <div class="header-left">
      <span class="header-prefix" aria-hidden="true">PROJECTS //</span>
      <span class="header-count">[ {projects.length} ]</span>
      {#if error}
        <span class="error-inline" role="alert">{error}</span>
      {/if}
    </div>

    <div class="header-right">
      <div class="title-search">
        <svg class="search-icon" viewBox="0 0 14 14" fill="none" aria-hidden="true">
          <circle cx="6.25" cy="6.25" r="4.25" stroke="currentColor" stroke-width="1.35" />
          <line x1="9.4" y1="9.4" x2="12.5" y2="12.5" stroke="currentColor" stroke-width="1.35" stroke-linecap="round" />
        </svg>
        <input
          bind:this={searchInputEl}
          type="text"
          class="title-input"
          placeholder="Filter projects..."
          aria-label="Filter projects"
          bind:value={filterText}
          use:clearOnEscape
        />
        {#if filterText}
          <button
            type="button"
            class="title-clear"
            aria-label="Clear project filter"
            onclick={() => (filterText = '')}
          >
            ×
          </button>
        {/if}
      </div>
    </div>
  </div>

  <div class="board">
    {#each PROJECT_STATUS_COLUMNS as col (col.value)}
      {@const colProjects = projectsByStatus(col.value)}
      <section
        class="column"
        class:indefinite={col.value === ProjectStatus.ProjectStatusIndefinite}
        class:drop-active={dropColumn === col.value}
        style="--col-color: {col.color}; --col-glow: {col.glow}"
        aria-label={col.label}
        ondragover={(e) => {
          e.preventDefault();
          dropColumn = col.value;
        }}
        ondragleave={(e) => {
          if (e.currentTarget === e.target) dropColumn = null;
        }}
        ondrop={(e) => void handleDrop(e, col.value)}
      >
        <header class="col-header">
          <div class="col-left">
            <h2 class="col-title">{col.label}</h2>
            <span class="col-dot" aria-hidden="true"></span>
          </div>

          <div class="col-right">
            <span class="col-count">[ {colProjects.length} ]</span>
            <button
              type="button"
              class="col-add"
              title={`Add project to ${col.label}`}
              aria-label={`Add project to ${col.label}`}
              disabled={picking}
              onclick={() => onAddProject(col.value)}
            >
              +
            </button>
          </div>
        </header>

        <div class="col-cards">
          {#each colProjects as project (project.id)}
            <div
              class="project-card"
              class:selected={project.id === selectedProjectId}
              class:dragging={draggedId === project.id}
              role="button"
              tabindex="0"
              draggable="true"
              title={`Open ${project.name} knowledge base`}
              ondragstart={(e) => handleDragStart(e, project)}
              ondragend={handleDragEnd}
              onclick={() => onOpenProject(project)}
              onkeydown={(e) => {
                if (e.target !== e.currentTarget) return;
                if (e.key === 'F2') {
                  e.preventDefault();
                  startRename(project);
                  return;
                }
                if (e.key === 'Enter' || e.key === ' ') {
                  e.preventDefault();
                  onOpenProject(project);
                }
              }}
            >
              <div class="card-head">
                <div class="card-actions">
                  <button
                    type="button"
                    class="card-action-btn"
                    aria-label={`Open folder for ${project.name}`}
                    title={`Open folder (${project.folder})`}
                    onclick={(e) => void handleOpenFolder(e, project)}
                  >
                    <svg viewBox="0 0 12 12" fill="none" aria-hidden="true">
                      <path
                        d="M1.5 3.25C1.5 2.7 1.95 2.25 2.5 2.25H4.6L5.55 3.35H9.5C10.05 3.35 10.5 3.8 10.5 4.35V8.75C10.5 9.3 10.05 9.75 9.5 9.75H2.5C1.95 9.75 1.5 9.3 1.5 8.75V3.25Z"
                        stroke="currentColor"
                        stroke-width="1.2"
                        stroke-linejoin="round"
                      />
                    </svg>
                  </button>
                  <button
                    type="button"
                    class="card-action-btn"
                    aria-label={`Open tasks for ${project.name}`}
                    title="Open tasks"
                    onclick={(e) => {
                      e.stopPropagation();
                      onOpenProjectTasks(project);
                    }}
                  >
                    <svg viewBox="0 0 12 12" fill="none" aria-hidden="true">
                      <path
                        d="M1 3.25 2.25 4.5 4.5 2M6.5 3.25H11M1 8.25 2.25 9.5 4.5 7M6.5 8.25H11"
                        stroke="currentColor"
                        stroke-width="1.25"
                        stroke-linecap="round"
                        stroke-linejoin="round"
                      />
                    </svg>
                  </button>
                  <button
                    type="button"
                    class="card-action-btn"
                    aria-label={`Rename ${project.name}`}
                    title="Rename project (F2)"
                    disabled={!!optimisticStatuses[project.id]}
                    onclick={(e) => {
                      e.stopPropagation();
                      startRename(project);
                    }}
                  >
                    <svg viewBox="0 0 12 12" fill="none" aria-hidden="true">
                      <path d="M1.75 10.25 2.5 7.5 8.3 1.7 10.3 3.7 4.5 9.5Z M7 3 9 5"
                        stroke="currentColor" stroke-width="1.2" stroke-linejoin="round" />
                    </svg>
                  </button>
                  <button
                    type="button"
                    class="card-action-btn danger"
                    aria-label={`Delete ${project.name}`}
                    title="Delete project"
                    onclick={(e) => requestDelete(e, project)}
                  >
                    <svg viewBox="0 0 12 12" fill="none" aria-hidden="true">
                      <path
                        d="M2.25 3.25H9.75M4.5 3.25V2.25C4.5 1.97 4.72 1.75 5 1.75H7C7.28 1.75 7.5 1.97 7.5 2.25V3.25M3.25 3.25L3.7 9.55C3.73 9.95 4.06 10.25 4.45 10.25H7.55C7.94 10.25 8.27 9.95 8.3 9.55L8.75 3.25"
                        stroke="currentColor"
                        stroke-width="1.15"
                        stroke-linecap="round"
                        stroke-linejoin="round"
                      />
                    </svg>
                  </button>
                </div>
                <span class="card-title">{project.name}</span>
              </div>

              {#if project.description?.trim()}
                <p class="card-desc">{project.description.trim()}</p>
              {/if}
            </div>
          {/each}

          {#if colProjects.length === 0}
            <p class="col-empty">
              {col.value === ProjectStatus.ProjectStatusIndefinite ? 'PERPETUAL PROJECTS' : 'EMPTY'}
            </p>
          {/if}
        </div>
      </section>
    {/each}
  </div>
</main>

{#if renameTarget}
  <dialog
    class="confirm-modal rename-modal"
    aria-labelledby="rename-project-title"
    closedby={renaming ? 'none' : 'any'}
    use:showRename
    onclose={() => (renameTarget = null)}
  >
    <header class="confirm-head">
      <h2 id="rename-project-title" class="confirm-title">RENAME PROJECT</h2>
    </header>
    <form class="confirm-body" onsubmit={saveRename}>
      <input class="title-input" aria-label="Project name" bind:value={renameDraft}
        required autocomplete="off" spellcheck="false" readonly={renaming} />
      <p class="confirm-path" title={renameTarget.folder}>{renameTarget.folder}</p>
      {#if renameError}
        <span class="error-inline" role="alert">{renameError}</span>
      {/if}
      <div class="confirm-actions">
        <button type="button" class="etched-btn" disabled={renaming}
          onclick={(e) => e.currentTarget.closest('dialog')?.close()}>CANCEL</button>
        <button type="submit" class="etched-btn" disabled={!canRename}>
          {renaming ? 'SAVING…' : 'RENAME'}
        </button>
      </div>
    </form>
  </dialog>
{/if}

{#if pendingDelete}
  <div
    class="confirm-backdrop"
    role="presentation"
    onpointerdown={(e) => {
      deleteBackdropPointerDown = e.target === e.currentTarget;
    }}
    onclick={(e) => {
      const shouldClose = deleteBackdropPointerDown && e.target === e.currentTarget;
      deleteBackdropPointerDown = false;
      if (shouldClose && !deleting) pendingDelete = null;
    }}
  >
    <div class="confirm-modal" role="dialog" aria-modal="true" aria-labelledby="delete-project-title">
      <header class="confirm-head">
        <h2 id="delete-project-title" class="confirm-title">DELETE PROJECT</h2>
      </header>
      <div class="confirm-body">
        <p class="confirm-copy">
          Remove <strong>{pendingDelete.name}</strong> from Steel? Its chats, tickets, and docs will be deleted. The folder on disk will not be touched.
        </p>
        <p class="confirm-path" title={pendingDelete.folder}>{pendingDelete.folder}</p>
        <div class="confirm-actions">
          <button
            type="button"
            class="etched-btn"
            disabled={deleting}
            onclick={() => (pendingDelete = null)}
          >
            CANCEL
          </button>
          <button
            type="button"
            class="etched-btn danger-btn"
            disabled={deleting}
            onclick={() => void confirmDelete()}
          >
            {deleting ? 'DELETING…' : 'DELETE'}
          </button>
        </div>
      </div>
    </div>
  </div>
{/if}

<style>
  .projects-view {
    flex: 1 1 auto;
    min-height: 0;
    display: flex;
    flex-direction: column;
    gap: 14px;
    padding: 18px clamp(16px, 3vw, 32px) 22px;
    overflow: hidden;
  }

  .board-header {
    flex: 0 0 auto;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 14px;
    flex-wrap: wrap;
  }

  .header-left {
    display: flex;
    align-items: center;
    gap: 10px;
    min-width: 0;
  }

  .header-prefix {
    font-size: 10.5px;
    font-weight: 500;
    letter-spacing: 0.14em;
    color: #71717a;
    user-select: none;
  }

  .header-count {
    font-size: 10.5px;
    letter-spacing: 0.08em;
    font-variant-numeric: tabular-nums;
    color: #71717a;
    user-select: none;
  }

  .error-inline {
    font-size: 12px;
    color: #f87171;
  }

  .header-right {
    display: flex;
    align-items: center;
    gap: 10px;
  }

  .title-search {
    position: relative;
    display: inline-flex;
    align-items: center;
    width: 210px;
  }

  .search-icon {
    position: absolute;
    left: 10px;
    width: 12px;
    height: 12px;
    color: #52525b;
    pointer-events: none;
  }

  .title-input {
    width: 100%;
    height: 28px;
    padding: 0 24px 0 28px;
    border-radius: 8px;
    background: #141417;
    border: 1px solid rgba(255, 255, 255, 0.07);
    box-shadow: inset 0 1px 3px rgba(0, 0, 0, 0.45);
    color: #e4e4e7;
    font-size: 12px;
    outline: none;
    transition: border-color 140ms ease;
  }

  .title-input::placeholder {
    color: #52525b;
  }

  .title-input:focus {
    border-color: rgba(255, 255, 255, 0.22);
  }

  .title-clear {
    position: absolute;
    right: 6px;
    width: 16px;
    height: 16px;
    padding: 0;
    border: none;
    background: transparent;
    color: #71717a;
    font-size: 13px;
    line-height: 1;
    cursor: pointer;
  }

  .title-clear:hover {
    color: #f4f4f5;
  }

  .etched-btn {
    height: 28px;
    padding: 0 12px;
    border-radius: 8px;
    background: #141417;
    border: 1px solid #09090b;
    box-shadow:
      inset 0 1px 3px rgba(0, 0, 0, 0.55),
      0 1px 0 rgba(255, 255, 255, 0.08);
    color: #d4d4d8;
    font-size: 10.5px;
    font-weight: 500;
    letter-spacing: 0.12em;
    cursor: pointer;
    transition: color 140ms ease, border-color 140ms ease;
  }

  .etched-btn:hover {
    color: #f4f4f5;
    border-color: rgba(255, 255, 255, 0.16);
  }

  .board {
    flex: 1 1 auto;
    min-height: 0;
    display: grid;
    grid-template-columns: repeat(5, minmax(205px, 1fr));
    gap: 14px;
    overflow-x: auto;
    padding-bottom: 4px;
  }

  .column {
    min-height: 0;
    display: flex;
    flex-direction: column;
    border-radius: 14px;
    background: #141417;
    border: 1px solid #09090b;
    box-shadow:
      inset 0 2px 5px rgba(0, 0, 0, 0.55),
      0 1px 0 rgba(255, 255, 255, 0.08);
    overflow: hidden;
    transition: border-color 160ms ease;
  }

  .column.indefinite {
    background: linear-gradient(180deg, rgba(192, 132, 252, 0.04) 0%, #141417 96px);
  }

  .column.drop-active {
    border-color: var(--col-color);
  }

  .col-header {
    flex: 0 0 auto;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    padding: 14px 13px 13px;
    border-bottom: 1px solid rgba(255, 255, 255, 0.07);
    background-image: radial-gradient(circle 0.75px at 50% 50%, rgba(255, 255, 255, 0.09) 100%, transparent 100%);
    background-size: 7px 7px;
    user-select: none;
  }

  .col-left {
    display: flex;
    align-items: center;
    gap: 8px;
    min-width: 0;
  }

  .col-title {
    margin: 0;
    font-size: 11px;
    font-weight: 500;
    letter-spacing: 0.13em;
    text-transform: uppercase;
    color: #d4d4d8;
    white-space: nowrap;
  }

  .col-dot {
    width: 6px;
    height: 6px;
    flex: 0 0 auto;
    border-radius: 50%;
    background: var(--col-color);
    box-shadow: 0 0 6px var(--col-glow);
  }

  .col-right {
    display: flex;
    align-items: center;
    gap: 6px;
    flex: 0 0 auto;
  }

  .col-count {
    font-size: 10.5px;
    letter-spacing: 0.08em;
    font-variant-numeric: tabular-nums;
    color: #71717a;
    white-space: nowrap;
  }

  .col-add {
    width: 20px;
    height: 20px;
    padding: 0;
    border: none;
    border-radius: 5px;
    background: transparent;
    color: #52525b;
    font-size: 15px;
    line-height: 1;
    cursor: pointer;
    transition: color 150ms ease;
  }

  .col-add:hover {
    color: #f4f4f5;
  }

  .col-cards {
    flex: 1 1 auto;
    min-height: 0;
    overflow-y: auto;
    padding: 12px;
    display: flex;
    flex-direction: column;
    gap: 10px;
  }

  .project-card {
    width: 100%;
    padding: 13px 14px;
    border-radius: 10px;
    background: #18181b;
    border: 1px solid rgba(255, 255, 255, 0.08);
    box-shadow: 0 2px 6px rgba(0, 0, 0, 0.32);
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    gap: 8px;
    text-align: left;
    cursor: pointer;
    transition: border-color 160ms ease, opacity 150ms ease, transform 90ms ease;
  }

  .project-card:hover {
    border-color: rgba(255, 255, 255, 0.22);
  }

  .project-card.selected {
    border-color: rgba(244, 244, 245, 0.26);
  }

  .project-card.dragging {
    opacity: 0.4;
    cursor: grabbing;
  }

  .project-card:focus-visible {
    outline: 1px solid rgba(255, 255, 255, 0.3);
    outline-offset: 2px;
  }

  .card-head {
    width: 100%;
  }

  .card-actions {
    float: right;
    margin: 0 -5px 0 6px;
    display: inline-flex;
    align-items: center;
    gap: 2px;
    opacity: 0;
    pointer-events: none;
    transition: opacity 140ms ease;
  }

  .project-card:is(:hover, :focus-within) .card-actions {
    opacity: 1;
    pointer-events: auto;
  }

  .card-action-btn {
    width: 20px;
    height: 20px;
    padding: 0;
    border: none;
    border-radius: 5px;
    background: transparent;
    color: #92929c;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    cursor: pointer;
    transition: color 140ms ease, filter 140ms ease;
  }

  .card-action-btn svg {
    width: 12px;
    height: 12px;
  }

  .card-action-btn:is(:hover, :focus-visible) {
    color: #f4f4f5;
    filter: drop-shadow(0 0 4px rgba(244, 244, 245, 0.7));
    outline: none;
  }

  .card-action-btn.danger:is(:hover, :focus-visible) {
    color: #f87171;
    filter: drop-shadow(0 0 4px rgba(248, 113, 113, 0.75));
  }

  .confirm-backdrop {
    position: fixed;
    inset: 0;
    z-index: 50;
    display: flex;
    align-items: center;
    justify-content: center;
    padding: 24px;
  }

  .confirm-backdrop, .rename-modal::backdrop {
    background: rgba(9, 9, 11, 0.72);
    backdrop-filter: blur(4px);
  }

  .rename-modal {
    padding: 0;
  }

  .rename-modal .confirm-title {
    color: #e4e4e7;
  }

  .rename-modal .title-input {
    height: 34px;
    padding: 0 10px;
    font-size: 13px;
  }

  .confirm-modal {
    width: min(380px, 100%);
    border-radius: 14px;
    background: var(--bg);
    border: 1px solid #27272a;
    box-shadow:
      0 22px 54px rgba(0, 0, 0, 0.72),
      inset 0 1px 0 rgba(255, 255, 255, 0.05);
    overflow: hidden;
  }

  .confirm-head {
    padding: 12px 16px;
    border-bottom: 1px solid rgba(255, 255, 255, 0.06);
    background-image: radial-gradient(circle 0.7px at 50% 50%, rgba(255, 255, 255, 0.08) 100%, transparent 100%);
    background-size: 7px 7px;
  }

  .confirm-title {
    margin: 0;
    font-size: 11px;
    font-weight: 700;
    letter-spacing: 0.13em;
    color: #fca5a5;
  }

  .confirm-body {
    padding: 16px;
    display: flex;
    flex-direction: column;
    gap: 12px;
  }

  .confirm-copy {
    margin: 0;
    font-size: 12.5px;
    line-height: 1.5;
    color: #d4d4d8;
  }

  .confirm-copy strong {
    color: #f4f4f5;
    font-weight: 600;
  }

  .confirm-path {
    margin: 0;
    padding: 7px 10px;
    border-radius: 8px;
    background: #141417;
    border: 1px solid #09090b;
    font-size: 11px;
    color: #71717a;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }

  .confirm-actions {
    display: flex;
    justify-content: flex-end;
    gap: 8px;
    margin-top: 4px;
  }

  .danger-btn {
    color: #fca5a5;
    border-color: rgba(248, 113, 113, 0.32);
    background: rgba(248, 113, 113, 0.1);
  }

  .danger-btn:hover:not(:disabled) {
    color: #fecaca;
    border-color: rgba(248, 113, 113, 0.55);
  }

  .etched-btn:disabled {
    opacity: 0.55;
    cursor: default;
  }

  .card-title {
    display: block;
    font-size: 13.5px;
    font-weight: 500;
    line-height: 20px;
    color: #f4f4f5;
    letter-spacing: -0.01em;
    overflow-wrap: anywhere;
  }

  .card-desc {
    margin: 0;
    font-size: 11.5px;
    line-height: 1.4;
    color: #a1a1aa;
    display: -webkit-box;
    -webkit-line-clamp: 2;
    line-clamp: 2;
    -webkit-box-orient: vertical;
    overflow: hidden;
  }

  .col-empty {
    margin: auto 0;
    padding: 24px 8px;
    text-align: center;
    font-size: 9.5px;
    letter-spacing: 0.16em;
    color: #3f3f46;
    user-select: none;
  }

  .col-cards::-webkit-scrollbar,
  .board::-webkit-scrollbar {
    width: 6px;
    height: 6px;
  }

  .col-cards::-webkit-scrollbar-track,
  .board::-webkit-scrollbar-track {
    background: transparent;
  }

  .col-cards::-webkit-scrollbar-thumb,
  .board::-webkit-scrollbar-thumb {
    background: #27272a;
    border-radius: 3px;
  }
</style>
