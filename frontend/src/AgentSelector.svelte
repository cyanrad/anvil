<script lang="ts">
  import type {
    EffortLevel,
    ModelOption,
    ProviderOption,
  } from '../bindings/cardivore/internal/agent/models.js';
  import type { ModelConfig } from '../bindings/cardivore/internal/store/models.js';
  import { effortMeta, providerMeta } from './agentMeta.js';
  import { resolveProviderSwitch } from './modelConfig.js';

  type MenuKind = 'provider' | 'model' | 'effort' | null;

  let {
    providers,
    providerId,
    modelId,
    effort,
    modelConfig = null,
    inline = false,
    lockProvider = false,
    dropDown = false,
    disabled = false,
    onChange,
  }: {
    providers: ProviderOption[];
    providerId: string;
    modelId: string;
    effort: EffortLevel;
    modelConfig?: ModelConfig | null;
    inline?: boolean;
    lockProvider?: boolean;
    dropDown?: boolean;
    disabled?: boolean;
    onChange: (next: { providerId: string; modelId: string; effort: EffortLevel }) => void;
  } = $props();

  let openMenu = $state<MenuKind>(null);
  let rootEl: HTMLDivElement | undefined = $state();

  const activeProvider = $derived(
    providers.find((p) => p.id === providerId) ?? providers[0] ?? null,
  );
  const activeModels = $derived<ModelOption[]>(activeProvider?.models ?? []);
  const activeModel = $derived(
    activeModels.find((m) => m.id === modelId) ?? activeModels[0] ?? null,
  );
  const activeEfforts = $derived<EffortLevel[]>(activeModel?.efforts ?? []);

  const pMeta = $derived(providerMeta(activeProvider?.id ?? providerId, activeProvider?.name ?? 'Gemini'));
  const eMeta = $derived(effortMeta(effort));

  const toggleMenu = (kind: Exclude<MenuKind, null>): void => {
    if (disabled) return;
    openMenu = openMenu === kind ? null : kind;
  };

  const selectProvider = (p: ProviderOption): void => {
    const next = resolveProviderSwitch(p, modelConfig, modelId, effort);
    if (!next) return;
    onChange(next);
    openMenu = null;
  };

  const selectModel = (m: ModelOption): void => {
    const efforts = m.efforts ?? [];
    const nextEffort = efforts.includes(effort) ? effort : m.defaultEffort;
    onChange({
      providerId: activeProvider?.id ?? providerId,
      modelId: m.id,
      effort: nextEffort,
    });
    openMenu = null;
  };

  const selectEffort = (nextEffort: EffortLevel): void => {
    onChange({
      providerId: activeProvider?.id ?? providerId,
      modelId: activeModel?.id ?? modelId,
      effort: nextEffort,
    });
    openMenu = null;
  };

  const handleWindowMouseDown = (e: MouseEvent): void => {
    if (openMenu && rootEl && !rootEl.contains(e.target as Node)) {
      openMenu = null;
    }
  };

  const handleWindowKeydown = (e: KeyboardEvent): void => {
    if (openMenu && e.key === 'Escape') {
      e.preventDefault();
      e.stopPropagation();
      openMenu = null;
    }
  };
</script>

<svelte:window onmousedown={handleWindowMouseDown} onkeydown={handleWindowKeydown} />

{#if activeProvider && activeModel}
  <div class="agent-bar" class:inline class:drop-down={dropDown} class:menu-open={openMenu !== null} bind:this={rootEl}>
    <div class="slot">
      {#if lockProvider}
        <span
          class="trigger trigger-colored trigger-static"
          style="--accent: {pMeta.color}; --glow: {pMeta.glow}"
        >
          <span>{pMeta.label}</span>
        </span>
      {:else}
        <button
          type="button"
          class="trigger trigger-colored"
          class:open={openMenu === 'provider'}
          style="--accent: {pMeta.color}; --glow: {pMeta.glow}"
          aria-haspopup="listbox"
          aria-expanded={openMenu === 'provider'}
          aria-label="Select agent provider"
          {disabled}
          onmousedown={(e) => e.preventDefault()}
          onclick={() => toggleMenu('provider')}
        >
          <span>{pMeta.label}</span>
        </button>

        {#if openMenu === 'provider'}
          <div class="menu" role="listbox" aria-label="Agent provider">
            {#each providers as p (p.id)}
              {@const pm = providerMeta(p.id, p.name)}
              <button
                type="button"
                role="option"
                aria-selected={p.id === activeProvider.id}
                class="menu-item"
                class:selected={p.id === activeProvider.id}
                style="--accent: {pm.color}; --glow: {pm.glow}"
                onmousedown={(e) => e.preventDefault()}
                onclick={() => selectProvider(p)}
              >
                <span>{pm.label}</span>
              </button>
            {/each}
          </div>
        {/if}
      {/if}
    </div>

    <span class="sep" aria-hidden="true">{lockProvider ? '-' : '/'}</span>

    <div class="slot">
      <button
        type="button"
        class="trigger trigger-model"
        class:open={openMenu === 'model'}
        aria-haspopup="listbox"
        aria-expanded={openMenu === 'model'}
        aria-label="Select model"
        {disabled}
        onmousedown={(e) => e.preventDefault()}
        onclick={() => toggleMenu('model')}
      >
        <span>{activeModel.name}</span>
      </button>

      {#if openMenu === 'model'}
        <div class="menu" role="listbox" aria-label="Model">
          {#each activeModels as m (m.id)}
            <button
              type="button"
              role="option"
              aria-selected={m.id === activeModel.id}
              class="menu-item"
              class:selected={m.id === activeModel.id}
              style="--accent: #e4e4e7; --glow: rgba(228, 228, 231, 0.32)"
              onmousedown={(e) => e.preventDefault()}
              onclick={() => selectModel(m)}
            >
              <span>{m.name}</span>
            </button>
          {/each}
        </div>
      {/if}
    </div>

    {#if activeEfforts.length > 0}
    <span class="sep" aria-hidden="true">/</span>

    <div class="slot">
      <button
        type="button"
        class="trigger trigger-colored"
        class:open={openMenu === 'effort'}
        style="--accent: {eMeta.color}; --glow: {eMeta.glow}"
        aria-haspopup="listbox"
        aria-expanded={openMenu === 'effort'}
        aria-label="Select reasoning effort"
        {disabled}
        onmousedown={(e) => e.preventDefault()}
        onclick={() => toggleMenu('effort')}
      >
        <span>{eMeta.label}</span>
      </button>

      {#if openMenu === 'effort'}
        <div class="menu" role="listbox" aria-label="Reasoning effort">
          {#each activeEfforts as level (level)}
            {@const em = effortMeta(level)}
            <button
              type="button"
              role="option"
              aria-selected={level === effort}
              class="menu-item"
              class:selected={level === effort}
              style="--accent: {em.color}; --glow: {em.glow}"
              onmousedown={(e) => e.preventDefault()}
              onclick={() => selectEffort(level)}
            >
              <span>{em.label}</span>
            </button>
          {/each}
        </div>
      {/if}
    </div>
    {/if}
  </div>
{/if}

<style>
  /* Whisper-quiet etched strip seated in the bottom-left of .etched-well. */
  .agent-bar {
    position: absolute;
    left: 16px;
    bottom: 11px;
    z-index: 3;
    display: inline-flex;
    align-items: center;
    gap: 7px;
    user-select: none;
  }

  .agent-bar.inline {
    position: relative;
    left: auto;
    bottom: auto;
    z-index: 1;
  }

  .agent-bar.menu-open {
    z-index: 40;
  }

  .trigger-static {
    cursor: default;
  }

  .agent-bar.drop-down .menu {
    bottom: auto;
    top: calc(100% + 6px);
    animation-name: menu-in-down;
  }

  @keyframes menu-in-down {
    from {
      opacity: 0;
      transform: translateY(-3px);
    }
    to {
      opacity: 1;
      transform: translateY(0);
    }
  }

  .slot {
    position: relative;
    display: inline-flex;
    align-items: center;
  }

  .sep {
    font-size: 10.5px;
    color: #2f2f36;
    pointer-events: none;
  }

  .trigger {
    padding: 2px 3px;
    border: none;
    background: transparent;
    display: inline-flex;
    align-items: center;
    gap: 5px;
    font-size: 11.5px;
    font-weight: 500;
    letter-spacing: 0.02em;
    cursor: pointer;
    transition: color 150ms ease, opacity 150ms ease, text-shadow 150ms ease;
  }

  .trigger:focus-visible {
    outline: none;
  }

  .trigger:disabled {
    opacity: 0.45;
    cursor: default;
  }

  .trigger-colored {
    color: var(--accent);
    opacity: 0.78;
  }

  .trigger-colored:is(:hover, :focus-visible, .open):not(:disabled) {
    opacity: 1;
    text-shadow: 0 0 6px var(--glow);
  }

  .trigger-model {
    color: #71717a;
  }

  .trigger-model:is(:hover, :focus-visible, .open):not(:disabled) {
    color: #e4e4e7;
    text-shadow: 0 0 5px rgba(228, 228, 231, 0.28);
  }

  /* Compact etched popover opens upward so it never collides with ProjectSelector below .composer. */
  .menu {
    position: absolute;
    left: -6px;
    bottom: calc(100% + 8px);
    z-index: 25;
    min-width: 112px;
    padding: 8px 10px;
    border-radius: 9px;
    background: #16161a;
    border: 1px solid rgba(255, 255, 255, 0.07);
    box-shadow:
      0 10px 26px rgba(0, 0, 0, 0.65),
      inset 0 1px 0 rgba(255, 255, 255, 0.04);
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    gap: 6px;
    animation: menu-in 150ms cubic-bezier(0.22, 1, 0.36, 1) forwards;
  }

  @keyframes menu-in {
    from {
      opacity: 0;
      transform: translateY(3px);
    }
    to {
      opacity: 1;
      transform: translateY(0);
    }
  }

  .menu-item {
    width: 100%;
    padding: 2px 0;
    border: none;
    background: transparent;
    display: inline-flex;
    align-items: center;
    gap: 7px;
    font-size: 12px;
    font-weight: 500;
    letter-spacing: 0.01em;
    color: #52525b;
    text-shadow:
      0 -1px 0 rgba(0, 0, 0, 0.9),
      0 0.75px 0 rgba(255, 255, 255, 0.1);
    cursor: pointer;
    text-align: left;
    white-space: nowrap;
    transition: color 140ms ease, text-shadow 140ms ease;
  }

  .menu-item:focus-visible {
    outline: none;
  }

  .menu-item:is(:hover, :focus-visible) {
    color: var(--accent);
    text-shadow: 0 0 5px var(--glow);
  }

  .menu-item.selected {
    color: var(--accent);
    text-shadow: 0 0 4px var(--glow);
  }
</style>
