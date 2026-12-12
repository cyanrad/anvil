<script lang="ts">
  import { onMount } from 'svelte';
  import { CreateProject } from '../bindings/cardivore/internal/store/store.js';
  import { ProjectStatus, type Project } from '../bindings/cardivore/internal/store/models.js';
  import { PROJECT_STATUS_COLUMNS } from './projectMeta.js';

  let {
    folder,
    initialStatus = ProjectStatus.ProjectStatusIndefinite,
    onCreated,
    onCancel,
  }: {
    folder: string;
    initialStatus?: ProjectStatus;
    onCreated: (project: Project) => void;
    onCancel: () => void;
  } = $props();

  let name = $state('');
  let status = $state<ProjectStatus>(ProjectStatus.ProjectStatusIndefinite);
  let error = $state('');
  let saving = $state(false);
  let inputEl: HTMLInputElement | undefined = $state();
  let backdropPointerDown = false;

  onMount(() => {
    status = initialStatus;
    inputEl?.focus();
  });

  const submit = async (e: SubmitEvent): Promise<void> => {
    e.preventDefault();
    const trimmed = name.trim();
    if (!trimmed || saving) {
      if (!trimmed) error = 'Enter a project name';
      return;
    }

    saving = true;
    error = '';
    try {
      const project = await CreateProject({
        name: trimmed,
        folder,
        status,
        description: '',
        documentation: '',
        context: '',
      });
      onCreated(project);
    } catch (err) {
      error = err instanceof Error ? err.message : String(err);
      saving = false;
    }
  };

  const handleKeydown = (e: KeyboardEvent): void => {
    if (e.key === 'Escape' && !saving) {
      onCancel();
    }
  };
</script>

<svelte:window onkeydown={handleKeydown} />

<div
  class="backdrop"
  role="presentation"
  onpointerdown={(e) => {
    backdropPointerDown = e.target === e.currentTarget;
  }}
  onclick={(e) => {
    const shouldClose = backdropPointerDown && e.target === e.currentTarget && !saving;
    backdropPointerDown = false;
    if (shouldClose) onCancel();
  }}
>
  <div class="modal" role="dialog" aria-modal="true" aria-labelledby="modal-title">
    <form class="form" onsubmit={submit}>
      <p id="modal-title" class="modal-title">Enter Project Name</p>

      <input
        bind:this={inputEl}
        bind:value={name}
        type="text"
        class="pill-input"
        aria-label="Project name"
        disabled={saving}
      />

      <div class="status-pills" role="radiogroup" aria-label="Project status">
        {#each PROJECT_STATUS_COLUMNS as col (col.value)}
          <button
            type="button"
            class="status-pill"
            class:active={status === col.value}
            style="--dot-color: {col.color}; --dot-glow: {col.glow}"
            disabled={saving}
            onclick={() => (status = col.value)}
          >
            <span class="pill-dot" aria-hidden="true"></span>
            {col.label}
          </button>
        {/each}
      </div>

      {#if error}
        <p class="error" role="alert">{error}</p>
      {/if}

      <p class="folder-path">{folder}</p>
    </form>
  </div>
</div>

<style>
  .backdrop {
    position: fixed;
    inset: 0;
    z-index: 30;
    display: flex;
    align-items: center;
    justify-content: center;
    padding: 24px;
    background: rgba(9, 9, 11, 0.72);
    backdrop-filter: blur(4px);
  }

  .modal {
    width: min(420px, 100%);
    padding: 24px 24px 20px;
    border-radius: 18px;
    background: var(--bg);
    border: 1px solid #27272a;
    box-shadow:
      0 20px 50px rgba(0, 0, 0, 0.65),
      inset 0 1px 0 rgba(255, 255, 255, 0.05);
  }

  .form {
    display: flex;
    flex-direction: column;
    gap: 14px;
  }

  .modal-title {
    margin: 0;
    padding: 0 4px;
    font-size: 16px;
    font-weight: 500;
    color: #e4e4e7;
    letter-spacing: -0.01em;
    user-select: none;
  }

  /* Pill-rounded text field using the exact same carved metal recess as .etched-well. */
  .pill-input {
    width: 100%;
    padding: 13px 20px;
    border-radius: 999px;
    background: #141417;
    border: 1px solid #09090b;
    box-shadow:
      inset 0 2px 5px rgba(0, 0, 0, 0.55),
      0 1px 0 rgba(255, 255, 255, 0.09);
    color: #e4e4e7;
    caret-color: #e4e4e7;
    font-size: 14.5px;
    letter-spacing: -0.01em;
    outline: none;
  }

  .error {
    margin: 0;
    padding: 0 6px;
    font-size: 12px;
    color: #f87171;
    user-select: none;
  }

  .folder-path {
    margin: 0;
    padding: 0 6px;
    font-size: 12px;
    line-height: 1.45;
    color: #52525b;
    overflow-wrap: anywhere;
    user-select: none;
  }

  .status-pills {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
    padding: 0 2px;
  }

  .status-pill {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    height: 26px;
    padding: 0 10px;
    border-radius: 999px;
    background: #141417;
    border: 1px solid rgba(255, 255, 255, 0.08);
    color: #a1a1aa;
    font-size: 11px;
    font-weight: 500;
    cursor: pointer;
    transition: border-color 140ms ease, color 140ms ease, background 140ms ease;
  }

  .status-pill:hover {
    color: #e4e4e7;
    border-color: rgba(255, 255, 255, 0.2);
  }

  .status-pill.active {
    background: #1c1c21;
    border-color: var(--dot-color);
    color: #f4f4f5;
  }

  .pill-dot {
    width: 6px;
    height: 6px;
    border-radius: 50%;
    background: var(--dot-color);
    box-shadow: 0 0 6px var(--dot-glow);
  }
</style>
