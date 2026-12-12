<script lang="ts">
  import { onMount, untrack } from 'svelte';
  import type {
    EffortLevel,
    ProviderExtensions,
    ProviderOption,
  } from '../bindings/cardivore/internal/agent/models.js';
  import { GetProviderExtensions } from '../bindings/cardivore/internal/agent/runner.js';
  import type { ModelConfig } from '../bindings/cardivore/internal/store/models.js';
  import { SaveModelConfig } from '../bindings/cardivore/internal/store/store.js';
  import AgentSelector from './AgentSelector.svelte';
  import { providerMeta } from './agentMeta.js';
  import {
    extensionStatusMeta,
    filterMCPs,
    filterSkills,
    summarizeProviderExtensions,
    type ExtensionFilter,
  } from './extensionsMeta.js';
  import { resolveOverallDefault, resolveProviderDefault } from './modelConfig.js';
  import { clearOnEscape } from './searchInput.js';

  let {
    providers,
    config,
    onSaved,
  }: {
    providers: ProviderOption[];
    config: ModelConfig;
    onSaved: (next: ModelConfig) => void;
  } = $props();

  let saving = $state(false);
  let saveError = $state('');
  let activeProviderId = $state('gemini');
  let searchQuery = $state('');
  let statusFilter = $state<ExtensionFilter>('all');

  let extensionsByProvider = $state<Record<string, ProviderExtensions>>({});
  let loadingProviders = $state<Record<string, boolean>>({});
  const inFlight = new Set<string>();

  const overall = $derived(resolveOverallDefault(providers, config));

  const providerTabs = $derived.by(() => {
    if (providers.length > 0) return providers;
    return [
      { id: 'gemini', name: 'Gemini', models: [] },
      { id: 'claude', name: 'Claude', models: [] },
      { id: 'cursor', name: 'Cursor', models: [] },
    ] as ProviderOption[];
  });

  const activeProvider = $derived(
    providerTabs.find((p) => p.id === activeProviderId) ?? providerTabs[0] ?? null,
  );
  const activeExt = $derived(
    activeProvider ? extensionsByProvider[activeProvider.id] ?? null : null,
  );
  const activeLoading = $derived(
    activeProvider ? Boolean(loadingProviders[activeProvider.id]) : false,
  );
  const anyLoading = $derived(Object.values(loadingProviders).some(Boolean));

  const activeSummary = $derived(summarizeProviderExtensions(activeExt));
  const visibleMCPs = $derived(filterMCPs(activeExt?.mcps, searchQuery, statusFilter));
  const visibleSkills = $derived(filterSkills(activeExt?.skills, searchQuery, statusFilter));

  const fetchProvider = async (providerId: string, forceRefresh: boolean): Promise<void> => {
    if (!forceRefresh && inFlight.has(providerId)) return;
    inFlight.add(providerId);
    loadingProviders = { ...loadingProviders, [providerId]: true };
    try {
      const res = await GetProviderExtensions(providerId, forceRefresh);
      if (res) {
        extensionsByProvider = { ...extensionsByProvider, [providerId]: res };
      }
    } catch (err) {
      extensionsByProvider = {
        ...extensionsByProvider,
        [providerId]: {
          providerId,
          mcps: [],
          skills: [],
          fetchedAt: '',
          error: err instanceof Error ? err.message : String(err),
        },
      };
    } finally {
      inFlight.delete(providerId);
      loadingProviders = { ...loadingProviders, [providerId]: false };
    }
  };

  const refreshAll = (forceRefresh: boolean): void => {
    const ids = untrack(() => providerTabs.map((p) => p.id));
    for (const id of ids) {
      void fetchProvider(id, forceRefresh);
    }
  };

  onMount(() => {
    const initialDefault = untrack(() => overall?.providerId || providerTabs[0]?.id || 'gemini');
    activeProviderId = initialDefault;
    refreshAll(false);
  });

  const persist = async (next: ModelConfig): Promise<void> => {
    saving = true;
    saveError = '';
    try {
      const saved = await SaveModelConfig(next);
      onSaved(saved);
    } catch (err) {
      saveError = err instanceof Error ? err.message : String(err);
    } finally {
      saving = false;
    }
  };

  const updateOverall = (next: { providerId: string; modelId: string; effort: EffortLevel }): void => {
    void persist({
      defaultProviderId: next.providerId,
      defaultModelId: next.modelId,
      defaultEffort: next.effort,
      providerDefaults: { ...(config.providerDefaults ?? {}) },
      providerEfforts: { ...(config.providerEfforts ?? {}) },
    });
  };

  const updateProviderDefault = (next: { providerId: string; modelId: string; effort: EffortLevel }): void => {
    const nextEfforts = { ...(config.providerEfforts ?? {}) };
    if (next.effort) {
      nextEfforts[next.providerId] = next.effort;
    } else {
      delete nextEfforts[next.providerId];
    }
    void persist({
      defaultProviderId: overall?.providerId ?? config.defaultProviderId,
      defaultModelId: overall?.modelId ?? config.defaultModelId,
      defaultEffort: overall?.effort ?? config.defaultEffort,
      providerDefaults: {
        ...(config.providerDefaults ?? {}),
        [next.providerId]: next.modelId,
      },
      providerEfforts: nextEfforts,
    });
  };
</script>

<main class="settings-view">
  <header class="page-header">
    <div class="header-left">
      <span class="header-prefix" aria-hidden="true">SETTINGS //</span>
      {#if saving}
        <span class="status-note">SAVING…</span>
      {/if}
      {#if saveError}
        <span class="error-inline" role="alert">{saveError}</span>
      {/if}
    </div>

    <div class="header-right">
      <button
        type="button"
        class="refresh-btn"
        class:spinning={anyLoading}
        disabled={anyLoading}
        title="Re-check MCP health and skills across all providers"
        onclick={() => refreshAll(true)}
      >
        <svg viewBox="0 0 14 14" fill="none" aria-hidden="true">
          <path
            d="M11.5 7a4.5 4.5 0 1 1-1.32-3.18L11.5 5.1"
            stroke="currentColor"
            stroke-width="1.35"
            stroke-linecap="round"
            stroke-linejoin="round"
          />
          <path
            d="M11.5 2.5v2.6H8.9"
            stroke="currentColor"
            stroke-width="1.35"
            stroke-linecap="round"
            stroke-linejoin="round"
          />
        </svg>
        <span>{anyLoading ? 'CHECKING' : 'REFRESH ALL'}</span>
      </button>
    </div>
  </header>

  <!-- Default model selection band -->
  <section class="models-band" class:saving aria-label="Default model configuration">
    {#if overall}
      <div class="model-group primary-default">
        <span class="group-label">DEFAULT MODEL</span>
        <div class="selector-slot">
          <AgentSelector
            inline
            dropDown
            {providers}
            providerId={overall.providerId}
            modelId={overall.modelId}
            effort={overall.effort}
            modelConfig={config}
            onChange={updateOverall}
          />
        </div>
      </div>
    {/if}

    <div class="band-divider" aria-hidden="true"></div>

    <div class="model-group provider-defaults">
      <span class="group-label">PROVIDER DEFAULTS</span>
      <div class="provider-default-list">
        {#each providers as p (p.id)}
          {@const resolved = resolveProviderDefault(p, config)}
          {#if resolved}
            <div class="selector-slot">
              <AgentSelector
                inline
                dropDown
                lockProvider
                {providers}
                providerId={resolved.providerId}
                modelId={resolved.modelId}
                effort={resolved.effort}
                onChange={updateProviderDefault}
              />
            </div>
          {/if}
        {/each}
      </div>
    </div>
  </section>

  <!-- Providers MCPs & Skills section -->
  <section class="extensions-section" aria-label="Provider MCP servers and skills">
    <div class="extensions-toolbar">
      <div class="provider-tabs" role="tablist" aria-label="Providers">
        {#each providerTabs as p (p.id)}
          {@const pm = providerMeta(p.id, p.name)}
          {@const pExt = extensionsByProvider[p.id]}
          {@const pSum = summarizeProviderExtensions(pExt)}
          {@const pLoading = Boolean(loadingProviders[p.id])}
          <button
            type="button"
            role="tab"
            aria-selected={activeProvider?.id === p.id}
            class="provider-tab"
            class:active={activeProvider?.id === p.id}
            style="--accent: {pm.color}; --glow: {pm.glow}"
            onclick={() => (activeProviderId = p.id)}
          >
            <span class="tab-dot" class:pulsing={pLoading}></span>
            <span class="tab-name">{pm.label}</span>
            {#if pExt}
              <span class="tab-counts">
                {pSum.mcps.total}M · {pSum.skills.total}S
              </span>
              {#if pSum.totalErrors > 0}
                <span class="tab-err-badge" title="{pSum.totalErrors} erroring">{pSum.totalErrors}</span>
              {/if}
            {:else if pLoading}
              <span class="tab-counts">…</span>
            {/if}
          </button>
        {/each}
      </div>

      <div class="toolbar-controls">
        <div class="filter-pills" role="group" aria-label="Filter by status">
          {#each (['all', 'active', 'error'] as const) as f}
            <button
              type="button"
              class="filter-pill"
              class:active={statusFilter === f}
              class:error-pill={f === 'error'}
              onclick={() => (statusFilter = f)}
            >
              {f === 'all' ? 'ALL' : f === 'active' ? 'ACTIVE' : 'ERROR'}
              {#if f === 'error' && activeSummary.totalErrors > 0}
                <span class="pill-count">{activeSummary.totalErrors}</span>
              {/if}
            </button>
          {/each}
        </div>

        <div class="search-box">
          <svg class="search-icon" viewBox="0 0 14 14" fill="none" aria-hidden="true">
            <circle cx="6.25" cy="6.25" r="4.25" stroke="currentColor" stroke-width="1.35" />
            <line x1="9.4" y1="9.4" x2="12.5" y2="12.5" stroke="currentColor" stroke-width="1.35" stroke-linecap="round" />
          </svg>
          <input
            type="text"
            class="search-input"
            placeholder="Filter MCPs & skills"
            aria-label="Filter MCPs and skills"
            bind:value={searchQuery}
            use:clearOnEscape
          />
          {#if searchQuery}
            <button
              type="button"
              class="search-clear"
              aria-label="Clear filter"
              onclick={() => (searchQuery = '')}
            >
              ×
            </button>
          {/if}
        </div>
      </div>
    </div>

    {#if activeExt?.error}
      <div class="provider-alert" role="alert">
        <span class="alert-dot"></span>
        <span>{activeExt.error}</span>
      </div>
    {/if}

    <div class="panels-grid">
      <!-- MCP Servers Panel -->
      <div class="panel">
        <div class="panel-head">
          <div class="panel-head-left">
            <span class="panel-title">MCP SERVERS</span>
            <span class="panel-count">[ {activeSummary.mcps.active}/{activeSummary.mcps.total} ]</span>
            {#if activeSummary.mcps.error > 0}
              <span class="panel-err-chip">{activeSummary.mcps.error} ERR</span>
            {/if}
          </div>
          {#if activeProvider}
            <button
              type="button"
              class="panel-refresh"
              disabled={activeLoading}
              title="Re-check {activeProvider.name}"
              onclick={() => void fetchProvider(activeProvider.id, true)}
            >
              {activeLoading ? 'CHECKING…' : 'RECHECK'}
            </button>
          {/if}
        </div>

        <div class="panel-body">
          {#if activeLoading && !activeExt}
            <div class="empty-state">Checking MCP servers…</div>
          {:else if visibleMCPs.length === 0}
            <div class="empty-state">
              {activeSummary.mcps.total === 0
                ? 'No MCP servers configured for this provider.'
                : 'No MCP servers match the current filter.'}
            </div>
          {:else}
            {#each visibleMCPs as mcp (mcp.name + ':' + (mcp.source ?? ''))}
              {@const sm = extensionStatusMeta(mcp.status)}
              <div class="ext-row" class:is-error={mcp.status === 'error'}>
                <div class="row-top">
                  <div class="row-ident">
                    <span
                      class="status-led"
                      style="--led: {sm.color}; --led-glow: {sm.glow}"
                      aria-hidden="true"
                    ></span>
                    <span class="row-name" title={mcp.name}>{mcp.name}</span>
                    {#if mcp.transport}
                      <span class="meta-tag">{mcp.transport}</span>
                    {/if}
                    {#if mcp.source}
                      <span class="source-tag" title={mcp.source}>{mcp.source}</span>
                    {/if}
                  </div>
                  <span
                    class="status-pill"
                    style="--pill-fg: {sm.color}; --pill-bg: {sm.bg}; --pill-border: {sm.border}"
                  >
                    {sm.label}
                  </span>
                </div>

                {#if mcp.status === 'error' && mcp.detail}
                  <p class="row-detail error-text" title={mcp.detail}>{mcp.detail}</p>
                {:else if mcp.target}
                  <p class="row-detail" title={mcp.target}>{mcp.target}</p>
                {:else if mcp.detail}
                  <p class="row-detail" title={mcp.detail}>{mcp.detail}</p>
                {/if}
              </div>
            {/each}
          {/if}
        </div>
      </div>

      <!-- Skills Panel -->
      <div class="panel">
        <div class="panel-head">
          <div class="panel-head-left">
            <span class="panel-title">SKILLS</span>
            <span class="panel-count">[ {activeSummary.skills.active}/{activeSummary.skills.total} ]</span>
            {#if activeSummary.skills.error > 0}
              <span class="panel-err-chip">{activeSummary.skills.error} ERR</span>
            {/if}
          </div>
          {#if activeExt?.fetchedAt}
            <span class="panel-meta">LOCAL</span>
          {/if}
        </div>

        <div class="panel-body">
          {#if activeLoading && !activeExt}
            <div class="empty-state">Scanning skills…</div>
          {:else if visibleSkills.length === 0}
            <div class="empty-state">
              {activeSummary.skills.total === 0
                ? 'No skills discovered for this provider.'
                : 'No skills match the current filter.'}
            </div>
          {:else}
            {#each visibleSkills as skill (skill.name + ':' + (skill.source ?? ''))}
              {@const sm = extensionStatusMeta(skill.status)}
              <div class="ext-row" class:is-error={skill.status === 'error'}>
                <div class="row-top">
                  <div class="row-ident">
                    <span
                      class="status-led"
                      style="--led: {sm.color}; --led-glow: {sm.glow}"
                      aria-hidden="true"
                    ></span>
                    <span class="row-name" title={skill.name}>{skill.name}</span>
                    {#if skill.source}
                      <span class="source-tag" title={skill.path ?? skill.source}>{skill.source}</span>
                    {/if}
                  </div>
                  <span
                    class="status-pill"
                    style="--pill-fg: {sm.color}; --pill-bg: {sm.bg}; --pill-border: {sm.border}"
                  >
                    {sm.label}
                  </span>
                </div>

                {#if skill.status === 'error' && skill.detail}
                  <p class="row-detail error-text" title={skill.detail}>{skill.detail}</p>
                {:else if skill.description}
                  <p class="row-detail" title={skill.description}>{skill.description}</p>
                {:else if skill.detail}
                  <p class="row-detail" title={skill.detail}>{skill.detail}</p>
                {/if}
              </div>
            {/each}
          {/if}
        </div>
      </div>
    </div>
  </section>
</main>

<style>
  .settings-view {
    flex: 1 1 auto;
    min-height: 0;
    display: flex;
    flex-direction: column;
    gap: 14px;
    padding: 8px 18px 16px;
    overflow: hidden;
  }

  /* Header */
  .page-header {
    flex: 0 0 auto;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    min-height: 30px;
  }

  .header-left,
  .header-right {
    display: flex;
    align-items: center;
    gap: 10px;
  }

  .header-prefix {
    font-size: 11px;
    font-weight: 700;
    letter-spacing: 0.14em;
    color: #71717a;
    user-select: none;
  }

  .status-note {
    font-size: 10px;
    font-weight: 600;
    letter-spacing: 0.1em;
    color: #a1a1aa;
  }

  .error-inline {
    font-size: 11.5px;
    color: #f87171;
  }

  .refresh-btn {
    height: 28px;
    padding: 0 10px;
    border-radius: 8px;
    border: 1px solid #27272a;
    background: #141417;
    color: #a1a1aa;
    font-size: 10px;
    font-weight: 600;
    letter-spacing: 0.1em;
    display: inline-flex;
    align-items: center;
    gap: 6px;
    cursor: pointer;
    box-shadow:
      inset 0 1px 3px rgba(0, 0, 0, 0.45),
      0 1px 0 rgba(255, 255, 255, 0.05);
    transition: color 140ms ease, border-color 140ms ease;
  }

  .refresh-btn svg {
    width: 12px;
    height: 12px;
  }

  .refresh-btn.spinning svg {
    animation: spin 900ms linear infinite;
  }

  @keyframes spin {
    to {
      transform: rotate(360deg);
    }
  }

  .refresh-btn:hover:not(:disabled) {
    color: #f4f4f5;
    border-color: #3f3f46;
  }

  .refresh-btn:disabled {
    opacity: 0.6;
    cursor: default;
  }

  /* Default models band */
  .models-band {
    flex: 0 0 auto;
    position: relative;
    z-index: 20;
    padding: 12px 16px;
    border-radius: 14px;
    background: #141417;
    border: 1px solid #09090b;
    box-shadow:
      inset 0 2px 5px rgba(0, 0, 0, 0.55),
      0 1px 0 rgba(255, 255, 255, 0.08);
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 14px 20px;
    transition: opacity 140ms ease;
  }

  .models-band.saving {
    opacity: 0.85;
  }

  .model-group {
    display: flex;
    flex-direction: column;
    gap: 6px;
  }

  .group-label {
    font-size: 9.5px;
    font-weight: 700;
    letter-spacing: 0.12em;
    color: #52525b;
    user-select: none;
  }

  .band-divider {
    width: 1px;
    align-self: stretch;
    background: rgba(255, 255, 255, 0.06);
  }

  .provider-defaults {
    flex: 1 1 auto;
    min-width: 240px;
  }

  .provider-default-list {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 8px 18px;
  }

  .selector-slot {
    display: inline-flex;
    align-items: center;
  }

  /* Extensions section */
  .extensions-section {
    flex: 1 1 auto;
    min-height: 0;
    display: flex;
    flex-direction: column;
    gap: 10px;
  }

  .extensions-toolbar {
    flex: 0 0 auto;
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
  }

  .provider-tabs {
    display: flex;
    align-items: center;
    gap: 6px;
  }

  .provider-tab {
    height: 30px;
    padding: 0 11px;
    border-radius: 9px;
    border: 1px solid transparent;
    background: #141417;
    color: #71717a;
    font-size: 11.5px;
    font-weight: 600;
    display: inline-flex;
    align-items: center;
    gap: 7px;
    cursor: pointer;
    box-shadow:
      inset 0 1px 3px rgba(0, 0, 0, 0.45),
      0 1px 0 rgba(255, 255, 255, 0.05);
    transition: color 140ms ease, border-color 140ms ease, background 140ms ease;
  }

  .provider-tab:hover {
    color: #d4d4d8;
    border-color: rgba(255, 255, 255, 0.08);
  }

  .provider-tab.active {
    color: var(--accent);
    background: #1b1b20;
    border-color: rgba(255, 255, 255, 0.12);
    text-shadow: 0 0 8px var(--glow);
  }

  .tab-dot {
    width: 6px;
    height: 6px;
    border-radius: 999px;
    background: var(--accent);
    opacity: 0.45;
    transition: opacity 140ms ease, box-shadow 140ms ease;
  }

  .provider-tab.active .tab-dot {
    opacity: 1;
    box-shadow: 0 0 7px var(--glow);
  }

  .tab-dot.pulsing {
    animation: pulse 1.1s ease-in-out infinite;
  }

  @keyframes pulse {
    0%, 100% { opacity: 0.3; }
    50% { opacity: 1; }
  }

  .tab-counts {
    font-size: 10px;
    font-weight: 500;
    letter-spacing: 0.04em;
    color: #52525b;
    font-variant-numeric: tabular-nums;
    text-shadow: none;
  }

  .provider-tab.active .tab-counts {
    color: #a1a1aa;
  }

  .tab-err-badge {
    min-width: 16px;
    height: 16px;
    padding: 0 4px;
    border-radius: 999px;
    background: rgba(248, 113, 113, 0.16);
    border: 1px solid rgba(248, 113, 113, 0.35);
    color: #fca5a5;
    font-size: 9.5px;
    font-weight: 700;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    font-variant-numeric: tabular-nums;
    text-shadow: none;
  }

  .toolbar-controls {
    display: flex;
    align-items: center;
    gap: 8px;
  }

  .filter-pills {
    display: inline-flex;
    align-items: center;
    padding: 2px;
    border-radius: 8px;
    background: #141417;
    border: 1px solid #09090b;
    box-shadow: inset 0 1px 3px rgba(0, 0, 0, 0.5);
  }

  .filter-pill {
    height: 24px;
    padding: 0 8px;
    border: none;
    border-radius: 6px;
    background: transparent;
    color: #71717a;
    font-size: 9.5px;
    font-weight: 700;
    letter-spacing: 0.08em;
    display: inline-flex;
    align-items: center;
    gap: 5px;
    cursor: pointer;
    transition: color 120ms ease, background 120ms ease;
  }

  .filter-pill:hover {
    color: #d4d4d8;
  }

  .filter-pill.active {
    background: #232329;
    color: #f4f4f5;
  }

  .filter-pill.error-pill.active {
    background: rgba(248, 113, 113, 0.14);
    color: #fca5a5;
  }

  .pill-count {
    font-variant-numeric: tabular-nums;
    color: #f87171;
  }

  .search-box {
    position: relative;
    display: inline-flex;
    align-items: center;
  }

  .search-icon {
    position: absolute;
    left: 9px;
    width: 12px;
    height: 12px;
    color: #52525b;
    pointer-events: none;
  }

  .search-input {
    width: 190px;
    height: 28px;
    padding: 0 24px 0 27px;
    border-radius: 8px;
    border: 1px solid #09090b;
    background: #141417;
    color: #e4e4e7;
    font-size: 11.5px;
    box-shadow:
      inset 0 2px 4px rgba(0, 0, 0, 0.5),
      0 1px 0 rgba(255, 255, 255, 0.06);
    outline: none;
    transition: border-color 140ms ease;
  }

  .search-input::placeholder {
    color: #52525b;
  }

  .search-input:focus {
    border-color: #3f3f46;
  }

  .search-clear {
    position: absolute;
    right: 6px;
    border: none;
    background: transparent;
    color: #71717a;
    font-size: 14px;
    line-height: 1;
    cursor: pointer;
    padding: 0 2px;
  }

  .search-clear:hover {
    color: #e4e4e7;
  }

  .provider-alert {
    flex: 0 0 auto;
    padding: 8px 12px;
    border-radius: 10px;
    background: rgba(248, 113, 113, 0.08);
    border: 1px solid rgba(248, 113, 113, 0.25);
    color: #fca5a5;
    font-size: 11.5px;
    display: flex;
    align-items: center;
    gap: 8px;
  }

  .alert-dot {
    width: 6px;
    height: 6px;
    border-radius: 999px;
    background: #f87171;
    box-shadow: 0 0 6px rgba(248, 113, 113, 0.7);
    flex: 0 0 auto;
  }

  /* Two-column carved metal panels */
  .panels-grid {
    flex: 1 1 auto;
    min-height: 0;
    display: grid;
    grid-template-columns: minmax(0, 1fr) minmax(0, 1fr);
    gap: 12px;
  }

  @media (max-width: 760px) {
    .panels-grid {
      grid-template-columns: minmax(0, 1fr);
    }
  }

  .panel {
    min-height: 0;
    border-radius: 14px;
    background: #141417;
    border: 1px solid #09090b;
    box-shadow:
      inset 0 2px 5px rgba(0, 0, 0, 0.55),
      0 1px 0 rgba(255, 255, 255, 0.08);
    display: flex;
    flex-direction: column;
    overflow: hidden;
  }

  .panel-head {
    flex: 0 0 auto;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    padding: 10px 14px;
    border-bottom: 1px solid rgba(255, 255, 255, 0.05);
    background-image: radial-gradient(circle 0.7px at 50% 50%, rgba(255, 255, 255, 0.08) 100%, transparent 100%);
    background-size: 7px 7px;
    user-select: none;
  }

  .panel-head-left {
    display: flex;
    align-items: center;
    gap: 8px;
  }

  .panel-title {
    font-size: 10.5px;
    font-weight: 700;
    letter-spacing: 0.12em;
    color: #d4d4d8;
  }

  .panel-count {
    font-size: 10.5px;
    font-weight: 600;
    color: #71717a;
    font-variant-numeric: tabular-nums;
  }

  .panel-err-chip {
    padding: 1px 6px;
    border-radius: 999px;
    background: rgba(248, 113, 113, 0.14);
    border: 1px solid rgba(248, 113, 113, 0.3);
    color: #fca5a5;
    font-size: 9px;
    font-weight: 700;
    letter-spacing: 0.06em;
  }

  .panel-meta {
    font-size: 9.5px;
    font-weight: 600;
    letter-spacing: 0.1em;
    color: #52525b;
  }

  .panel-refresh {
    border: none;
    background: transparent;
    color: #71717a;
    font-size: 9.5px;
    font-weight: 700;
    letter-spacing: 0.1em;
    cursor: pointer;
    padding: 2px 4px;
    transition: color 130ms ease;
  }

  .panel-refresh:hover:not(:disabled) {
    color: #e4e4e7;
  }

  .panel-refresh:disabled {
    opacity: 0.5;
    cursor: default;
  }

  .panel-body {
    flex: 1 1 auto;
    min-height: 0;
    overflow-y: auto;
    padding: 8px 10px 10px;
    display: flex;
    flex-direction: column;
    gap: 6px;
    scrollbar-width: thin;
    scrollbar-color: #27272a transparent;
  }

  .empty-state {
    padding: 28px 14px;
    text-align: center;
    font-size: 12px;
    color: #52525b;
  }

  .ext-row {
    padding: 9px 11px;
    border-radius: 10px;
    background: #18181c;
    border: 1px solid rgba(255, 255, 255, 0.045);
    display: flex;
    flex-direction: column;
    gap: 4px;
    transition: border-color 140ms ease, background 140ms ease;
  }

  .ext-row:hover {
    border-color: rgba(255, 255, 255, 0.09);
    background: #1c1c21;
  }

  .ext-row.is-error {
    border-color: rgba(248, 113, 113, 0.22);
    background: rgba(248, 113, 113, 0.035);
  }

  .row-top {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    min-width: 0;
  }

  .row-ident {
    display: flex;
    align-items: center;
    gap: 7px;
    min-width: 0;
    flex: 1 1 auto;
  }

  .status-led {
    width: 6px;
    height: 6px;
    border-radius: 999px;
    background: var(--led);
    box-shadow: 0 0 6px var(--led-glow);
    flex: 0 0 auto;
  }

  .row-name {
    font-size: 12.5px;
    font-weight: 600;
    color: #e4e4e7;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }

  .meta-tag {
    flex: 0 0 auto;
    padding: 1px 5px;
    border-radius: 4px;
    background: rgba(255, 255, 255, 0.05);
    color: #a1a1aa;
    font-size: 9.5px;
    font-weight: 600;
    letter-spacing: 0.04em;
    text-transform: uppercase;
  }

  .source-tag {
    flex: 0 1 auto;
    min-width: 0;
    font-size: 10px;
    color: #52525b;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }

  .status-pill {
    flex: 0 0 auto;
    padding: 1px 7px;
    border-radius: 999px;
    background: var(--pill-bg);
    border: 1px solid var(--pill-border);
    color: var(--pill-fg);
    font-size: 9.5px;
    font-weight: 700;
    letter-spacing: 0.06em;
    text-transform: uppercase;
  }

  .row-detail {
    margin: 0;
    padding-left: 13px;
    font-size: 11px;
    line-height: 1.38;
    color: #71717a;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }

  .row-detail.error-text {
    color: #fca5a5;
    white-space: normal;
    word-break: break-word;
  }
</style>
