<script lang="ts">
  import { onMount } from 'svelte';
  import {
    CreateTicket,
    UpdateTicket,
  } from '../bindings/cardivore/internal/store/store.js';
  import {
    TicketStatus,
    TicketImportance,
    TicketUrgency,
    type Project,
    type Ticket,
  } from '../bindings/cardivore/internal/store/models.js';
  import {
    STATUS_COLUMNS,
    IMPORTANCE_OPTIONS,
    URGENCY_OPTIONS,
  } from './taskMeta.js';

  let {
    projectId,
    projects = [],
    ticket = null,
    initialStatus = TicketStatus.StatusTodo,
    onSaved,
    onCancel,
  }: {
    projectId: string;
    projects?: Project[];
    ticket?: Ticket | null;
    initialStatus?: TicketStatus;
    onSaved: (saved: Ticket) => void;
    onCancel: () => void;
  } = $props();

  let title = $state('');
  let targetProjectId = $state('');
  let status = $state<TicketStatus>(TicketStatus.StatusTodo);
  let importance = $state<TicketImportance>(TicketImportance.ImportanceValuable);
  let urgency = $state<TicketUrgency>(TicketUrgency.UrgencyLater);
  let description = $state('');

  let saving = $state(false);
  let error = $state('');
  let titleInput: HTMLInputElement | undefined = $state();
  let backdropPointerDown = false;

  // Gray options brighten to crisp white-grey when selected so they stand out cleanly from etched idle text.
  const activeTextColor = (color: string): string =>
    color === '#71717a' || color === '#52525b' || color === '#a1a1aa' ? '#e4e4e7' : color;

  const ticketProjectName = $derived(
    ticket && projects.length > 1
      ? (projects.find((p) => p.id === ticket.projectId)?.name ?? '')
      : '',
  );

  $effect(() => {
    title = ticket?.title ?? '';
    targetProjectId = ticket?.projectId ?? projectId;
    status = ticket?.status ?? initialStatus;
    importance = ticket?.importance ?? TicketImportance.ImportanceValuable;
    urgency = ticket?.urgency ?? TicketUrgency.UrgencyLater;
    description = ticket?.description ?? '';
    error = '';
  });

  onMount(() => {
    titleInput?.focus();
  });

  const save = async (): Promise<void> => {
    const trimmed = title.trim();
    if (!trimmed) {
      error = 'Task title is required';
      return;
    }
    if (saving) return;

    saving = true;
    error = '';
    try {
      const saved = ticket
        ? await UpdateTicket(ticket.id, {
            parentId: ticket.parentId,
            title: trimmed,
            status,
            importance,
            urgency,
            description,
            documentation: ticket.documentation,
            context: ticket.context,
          })
        : await CreateTicket({
            projectId: targetProjectId || projectId,
            parentId: null,
            title: trimmed,
            status,
            importance,
            urgency,
            description,
            documentation: '',
            context: '',
          });
      onSaved(saved);
    } catch (err) {
      error = err instanceof Error ? err.message : String(err);
      saving = false;
    }
  };

  const submit = (e: SubmitEvent): void => {
    e.preventDefault();
    void save();
  };

  const handleKeydown = (e: KeyboardEvent): void => {
    if (e.key === 'Escape' && !saving) {
      onCancel();
      return;
    }
    if ((e.ctrlKey || e.metaKey) && e.key === 'Enter') {
      e.preventDefault();
      void save();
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
  <div class="modal" role="dialog" aria-modal="true" aria-labelledby="task-modal-title">
    <header class="modal-header">
      <div class="header-left">
        <span class="header-code" aria-hidden="true">
          {ticket ? `CV-${ticket.id.slice(0, 4).toUpperCase()} //` : 'TASK //'}
        </span>
        <p id="task-modal-title" class="modal-title">{ticket ? 'EDIT TASK' : 'NEW TASK'}</p>
        {#if ticketProjectName}
          <span class="header-project" title={ticketProjectName}>{ticketProjectName}</span>
        {/if}
      </div>

      <button
        type="submit"
        form="task-modal-form"
        class="save-hotkey"
        aria-label={ticket ? 'Save task (Ctrl+Enter)' : 'Create task (Ctrl+Enter)'}
        disabled={saving}
      >
        {saving ? '[SAVING...]' : '[CTRL + ENTER]'}
      </button>
    </header>

    <form id="task-modal-form" class="form" onsubmit={submit}>
      <input
        bind:this={titleInput}
        bind:value={title}
        type="text"
        class="etched"
        placeholder="Task title"
        aria-label="Task title"
        disabled={saving}
      />

      {#if !ticket && projects.length > 1}
        <div class="project-field">
          <label class="col-label" for="task-modal-project">PROJECT</label>
          <select
            id="task-modal-project"
            class="etched project-select"
            bind:value={targetProjectId}
            disabled={saving}
          >
            {#each projects as proj (proj.id)}
              <option value={proj.id}>{proj.name}</option>
            {/each}
          </select>
        </div>
      {/if}

      <div class="columns">
        <div class="col" role="radiogroup" aria-label="Status">
          <span class="col-label">STATUS</span>
          <div class="col-list">
            {#each STATUS_COLUMNS as opt (opt.value)}
              <button
                type="button"
                role="radio"
                aria-checked={status === opt.value}
                class="etched-choice"
                class:selected={status === opt.value}
                style="--opt-color: {opt.color}; --opt-text: {activeTextColor(opt.color)}; --opt-glow: {opt.glow}"
                disabled={saving}
                onclick={() => (status = opt.value)}
              >
                <span class="socket-dot" aria-hidden="true"></span>
                <span>{opt.label}</span>
              </button>
            {/each}
          </div>
        </div>

        <div class="col col-divided" role="radiogroup" aria-label="Importance">
          <span class="col-label">IMPORTANCE</span>
          <div class="col-list">
            {#each IMPORTANCE_OPTIONS as opt (opt.value)}
              <button
                type="button"
                role="radio"
                aria-checked={importance === opt.value}
                class="etched-choice"
                class:selected={importance === opt.value}
                style="--opt-color: {opt.color}; --opt-text: {activeTextColor(opt.color)}; --opt-glow: {opt.glow}"
                disabled={saving}
                onclick={() => (importance = opt.value)}
              >
                <span class="socket-dot" aria-hidden="true"></span>
                <span>{opt.label}</span>
              </button>
            {/each}
          </div>
        </div>

        <div class="col col-divided" role="radiogroup" aria-label="Urgency">
          <span class="col-label">URGENCY</span>
          <div class="col-list">
            {#each URGENCY_OPTIONS as opt (opt.value)}
              <button
                type="button"
                role="radio"
                aria-checked={urgency === opt.value}
                class="etched-choice"
                class:selected={urgency === opt.value}
                style="--opt-color: {opt.color}; --opt-text: {activeTextColor(opt.color)}; --opt-glow: {opt.glow}"
                disabled={saving}
                onclick={() => (urgency = opt.value)}
              >
                <span class="socket-dot" aria-hidden="true"></span>
                <span>{opt.label}</span>
              </button>
            {/each}
          </div>
        </div>
      </div>

      <textarea
        class="etched area"
        rows={3}
        bind:value={description}
        placeholder="Description (optional)"
        aria-label="Task description"
        disabled={saving}
      ></textarea>

      {#if error}
        <p class="error" role="alert">{error}</p>
      {/if}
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
    background: rgba(9, 9, 11, 0.74);
    backdrop-filter: blur(4px);
  }

  .modal {
    width: min(480px, 100%);
    max-height: calc(100vh - 48px);
    display: flex;
    flex-direction: column;
    border-radius: 16px;
    background: var(--bg);
    border: 1px solid rgba(255, 255, 255, 0.08);
    box-shadow:
      0 24px 56px rgba(0, 0, 0, 0.7),
      inset 0 1px 0 rgba(255, 255, 255, 0.05);
    overflow: hidden;
  }

  /* Matching Nothing-style perforated dot header strip from the Kanban columns. */
  .modal-header {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    padding: 13px 20px;
    border-bottom: 1px solid rgba(255, 255, 255, 0.07);
    background-image: radial-gradient(circle 0.75px at 50% 50%, rgba(255, 255, 255, 0.09) 100%, transparent 100%);
    background-size: 7px 7px;
    user-select: none;
  }

  .header-left {
    display: flex;
    align-items: center;
    gap: 8px;
  }

  .save-hotkey {
    padding: 2px 4px;
    border: none;
    border-radius: 5px;
    background: transparent;
    color: #71717a;
    font-size: 10px;
    font-weight: 500;
    letter-spacing: 0.12em;
    cursor: pointer;
    transition: color 150ms ease, text-shadow 150ms ease, opacity 150ms ease;
  }

  .save-hotkey:is(:hover, :focus-visible):not(:disabled) {
    color: #f4f4f5;
    text-shadow:
      0 0 4px rgba(244, 244, 245, 0.7),
      0 0 10px rgba(244, 244, 245, 0.28);
    outline: none;
  }

  .save-hotkey:disabled {
    opacity: 0.45;
    cursor: default;
  }

  .header-code {
    font-size: 10.5px;
    letter-spacing: 0.12em;
    color: #52525b;
  }

  .modal-title {
    margin: 0;
    font-size: 11.5px;
    font-weight: 500;
    letter-spacing: 0.14em;
    color: #e4e4e7;
  }

  .header-project {
    max-width: 170px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    padding: 2px 7px;
    border-radius: 999px;
    background: rgba(255, 255, 255, 0.04);
    border: 1px solid rgba(255, 255, 255, 0.08);
    color: #a1a1aa;
    font-size: 10px;
    font-weight: 500;
    letter-spacing: 0.04em;
  }

  .project-field {
    display: flex;
    flex-direction: column;
    gap: 8px;
  }

  .project-select {
    cursor: pointer;
    color-scheme: dark;
    font-size: 13px;
    padding: 9px 12px;
  }

  .project-select option {
    background: #18181b;
    color: #e4e4e7;
  }

  .form {
    padding: 18px 20px 20px;
    display: flex;
    flex-direction: column;
    gap: 18px;
    overflow-y: auto;
    min-height: 0;
  }

  .etched {
    width: 100%;
    padding: 11px 14px;
    border-radius: 10px;
    background: #141417;
    border: 1px solid #09090b;
    box-shadow:
      inset 0 2px 5px rgba(0, 0, 0, 0.55),
      0 1px 0 rgba(255, 255, 255, 0.09);
    color: #e4e4e7;
    caret-color: #e4e4e7;
    font-size: 14px;
    line-height: 1.5;
    outline: none;
  }

  .etched::placeholder {
    color: #3f3f46;
  }

  .area {
    resize: vertical;
    min-height: 82px;
    max-height: 55vh;
  }

  /* Three vertical columns for Status, Importance, and Urgency. */
  .columns {
    display: grid;
    grid-template-columns: repeat(3, 1fr);
    gap: 14px;
    padding: 4px 2px;
  }

  .col {
    display: flex;
    flex-direction: column;
    gap: 10px;
    min-width: 0;
  }

  .col-divided {
    padding-left: 14px;
    border-left: 1px solid rgba(255, 255, 255, 0.06);
  }

  .col-label {
    font-size: 10px;
    font-weight: 500;
    letter-spacing: 0.14em;
    color: #52525b;
    text-shadow:
      0 -1px 0 rgba(0, 0, 0, 0.9),
      0 0.75px 0 rgba(255, 255, 255, 0.1);
    user-select: none;
  }

  .col-list {
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    gap: 7px;
  }

  /* Plain text carved straight into the metal panel (no button boxes or pill borders). */
  .etched-choice {
    padding: 1px 0;
    border: none;
    background: transparent;
    display: inline-flex;
    align-items: center;
    gap: 8px;
    cursor: pointer;
    font-size: 12.5px;
    font-weight: 500;
    letter-spacing: 0.02em;
    color: #46464f;
    text-shadow:
      0 -1px 0 rgba(0, 0, 0, 0.95),
      0 0.75px 0 rgba(255, 255, 255, 0.13);
    user-select: none;
    transition: color 160ms ease, text-shadow 160ms ease;
  }

  .etched-choice:focus-visible {
    outline: 1px solid rgba(255, 255, 255, 0.25);
    outline-offset: 3px;
    border-radius: 3px;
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

  .etched-choice:hover:not(.selected) {
    color: #9f9fa9;
  }

  .etched-choice:hover:not(.selected) .socket-dot {
    background: var(--opt-color);
    box-shadow: 0 0 4px var(--opt-glow);
  }

  .etched-choice.selected {
    color: var(--opt-text);
    text-shadow: 0 0 8px var(--opt-glow);
  }

  .etched-choice.selected .socket-dot {
    background: var(--opt-color);
    box-shadow:
      0 0 4px var(--opt-glow),
      0 0 8px var(--opt-glow);
  }

  .error {
    margin: 0;
    padding-left: 2px;
    font-size: 12px;
    color: #f87171;
  }
</style>
