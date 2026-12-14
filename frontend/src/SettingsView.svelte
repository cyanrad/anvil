<script lang="ts">
  import IconButton from './IconButton.svelte';
  import { untrack } from 'svelte';
  import type {
    EffortLevel,
    ProviderExtensions,
    ProviderOption,
  } from '../bindings/steel/internal/agent/models.js';
  import { GetProviderExtensions } from '../bindings/steel/internal/agent/runner.js';
  import type { ModelConfig } from '../bindings/steel/internal/store/models.js';
  import { GetGlobalContext, SaveGlobalContext, SaveModelConfig } from '../bindings/steel/internal/store/store.js';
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
    active,
    providers,
    config,
    onSaved,
  }: {
    active: boolean;
    providers: ProviderOption[];
    config: ModelConfig;
    onSaved: (next: ModelConfig) => void;
  } = $props();

  const tabs = ['Models', 'MCPs & Skills', 'Context'] as const;
  let tab = $state<(typeof tabs)[number]>('Models');
  let saving = $state(false);
  let saveError = $state('');
  let activeProviderId = $state('');
  let searchQuery = $state('');
  let statusFilter = $state<ExtensionFilter>('all');

  let extensionsByProvider = $state<Partial<Record<string, ProviderExtensions>>>({});
  let loadingProviders = $state<Record<string, boolean>>({});

  const overall = $derived(resolveOverallDefault(providers, config));
  const titleEnabled = $derived(!config.disableTitleGeneration);
  const titleModel = $derived.by(() => {
    const { titleProviderId, titleModelId, titleEffort } = config;
    const provider = providers.find((p) => p.id === titleProviderId);
    if (!provider || !titleModelId || !provider.models?.some((m) => m.id === titleModelId)) return overall;
    return resolveOverallDefault(providers, {
      ...config,
      defaultProviderId: provider.id,
      defaultModelId: titleModelId,
      defaultEffort: titleEffort ?? '',
    });
  });

  const activeProvider = $derived(
    providers.find((p) => p.id === (activeProviderId || overall?.providerId)) ?? providers[0],
  );
  const activeExt = $derived(
    activeProvider ? extensionsByProvider[activeProvider.id] ?? null : null,
  );
  const activeLoading = $derived(
    activeProvider ? Boolean(loadingProviders[activeProvider.id]) : false,
  );
  const activeSummary = $derived(summarizeProviderExtensions(activeExt));
  const visibleMCPs = $derived(filterMCPs(activeExt?.mcps, searchQuery, statusFilter));
  const visibleSkills = $derived(filterSkills(activeExt?.skills, searchQuery, statusFilter));

  const fetchProvider = async (providerId: string, forceRefresh = false): Promise<void> => {
    if (loadingProviders[providerId] || (!forceRefresh && extensionsByProvider[providerId])) return;
    loadingProviders[providerId] = true;
    try {
      extensionsByProvider[providerId] = await GetProviderExtensions(providerId, forceRefresh);
    } catch (err) {
      extensionsByProvider[providerId] = {
        providerId, mcps: [], skills: [], fetchedAt: '',
        ...extensionsByProvider[providerId],
        error: err instanceof Error ? err.message : String(err),
      };
    } finally {
      loadingProviders[providerId] = false;
    }
  };

  // Only the startup provider list triggers discovery, never view or tab changes.
  $effect(() => {
    for (const { id } of providers) {
      untrack(() => void fetchProvider(id));
    }
  });

  let contextBase = $state<string | null>(null);
  let draft = $state('');
  let contextPending = $state<'load' | 'save' | null>(null);
  let contextError = $state('');
  const dirty = $derived(contextBase !== null && draft !== contextBase);
  // Match the prompt budget in buildGlobalAgentsPrefix, not the file size.
  const overBudget = $derived(new TextEncoder().encode(
    draft.replace(/<!--[\s\S]*?(?:-->|$)/g, '').trim(),
  ).length > 6000);

  const loadContext = async (): Promise<void> => {
    contextPending = 'load';
    contextError = '';
    try {
      contextBase = await GetGlobalContext();
      draft = contextBase;
    } catch (err) {
      contextError = err instanceof Error ? err.message : String(err);
    } finally {
      contextPending = null;
    }
  };

  $effect(() => {
    if (!active || tab !== 'Context') return;
    untrack(() => {
      if (!dirty && !contextPending) void loadContext();
    });
  });

  const saveContext = async (): Promise<void> => {
    if (!dirty || contextPending || contextBase === null) return;
    const content = draft;
    contextPending = 'save';
    contextError = '';
    try {
      await SaveGlobalContext(contextBase, content);
      contextBase = content;
    } catch (err) {
      contextError = err instanceof Error ? err.message : String(err);
    } finally {
      contextPending = null;
    }
  };

  const persist = async (changes: Partial<ModelConfig>): Promise<void> => {
    saving = true;
    saveError = '';
    try {
      const saved = await SaveModelConfig({ ...config, ...changes });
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

{#if active}
  <main class="settings-view">
    <header class="page-header">
      <span class="header-prefix" aria-hidden="true">SETTINGS //</span>
      <nav aria-label="Settings">
        {#each tabs as name}
          <button type="button" class="settings-tab" aria-current={tab === name ? 'page' : undefined}
            onclick={() => (tab = name)}>{name}</button>
        {/each}
      </nav>
      {#if tab === 'Models' && saving}
        <span class="status-note">SAVING…</span>
      {/if}
      {#if tab === 'Models' && saveError}
        <span class="error-inline" role="alert">{saveError}</span>
      {/if}
    </header>

    {#if tab === 'Models'}
      {@render models()}
    {:else if tab === 'MCPs & Skills'}
      {@render extensions()}
    {:else}
      {@render contextEditor()}
    {/if}
  </main>
{/if}

{#snippet models()}
  <section class="models-band" class:saving inert={saving} aria-label="Default model configuration">
    {#if overall}
      <div class="model-group">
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

    {#if titleModel}
      <div class="model-group">
        <div class="title-controls">
          <label class="group-label title-toggle">
            <input
              type="checkbox"
              checked={titleEnabled}
              onchange={(e) => {
                const enabled = e.currentTarget.checked;
                e.currentTarget.checked = titleEnabled;
                void persist({ disableTitleGeneration: !enabled });
              }}
            />
            GENERATE CHAT TITLES
          </label>
          {#if config.titleProviderId && titleEnabled}
            <IconButton
              compact
              icon="reset"
              label="Use the default chat model for titles"
              onclick={() => void persist({ titleProviderId: '', titleModelId: '', titleEffort: '' })}
            />
          {/if}
        </div>
        <div class="selector-slot" inert={!titleEnabled} role="group" aria-label="Title generation model">
          <AgentSelector
            inline
            dropDown
            {providers}
            providerId={titleModel.providerId}
            modelId={titleModel.modelId}
            effort={titleModel.effort}
            modelConfig={config}
            onChange={(next) => void persist({
              titleProviderId: next.providerId,
              titleModelId: next.modelId,
              titleEffort: next.effort,
            })}
          />
        </div>
      </div>
    {/if}

    <div class="model-group">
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
{/snippet}

{#snippet extensions()}
  <section class="extensions-section" aria-label="Provider MCP servers and skills">
    <div class="extensions-toolbar">
      <div class="provider-tabs" role="group" aria-label="Providers">
        {#each providers as p (p.id)}
          {@const pm = providerMeta(p.id, p.name)}
          {@const pExt = extensionsByProvider[p.id]}
          {@const pSum = summarizeProviderExtensions(pExt)}
          {@const pLoading = Boolean(loadingProviders[p.id])}
          <div
            class="provider-tab"
            class:active={activeProvider?.id === p.id}
            style="--accent: {pm.color}; --glow: {pm.glow}"
          >
            <button type="button" class="provider-select" aria-pressed={activeProvider?.id === p.id}
              onclick={() => (activeProviderId = p.id)}>
              <span class="tab-dot"></span>
              {pm.label}
              {#if pExt}
                <span class="tab-counts">{pSum.mcps.total}M · {pSum.skills.total}S</span>
                {#if pSum.totalErrors > 0 || pExt.error}
                  <span class="tab-err-badge">{pSum.totalErrors || '!'}</span>
                {/if}
              {/if}
            </button>
            <button type="button" class="refresh-btn" disabled={pLoading}
              title="Refresh {pm.label}" aria-label="Refresh {pm.label} MCPs and skills"
              onclick={() => void fetchProvider(p.id, true)}>
              <svg viewBox="0 0 14 14" fill="none" stroke="currentColor" stroke-width="1.35"
                stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                <path d="M11.5 7a4.5 4.5 0 1 1-1.32-3.18L11.5 5.1M11.5 2.5v2.6H8.9" />
              </svg>
            </button>
          </div>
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
        </div>

        <div class="panel-body">
          {#if activeLoading && !activeExt}
            <div class="empty-state">Checking…</div>
          {:else if visibleMCPs.length === 0}
            <div class="empty-state">
              {activeSummary.mcps.total === 0 ? 'No MCP servers' : 'No matches'}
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
        </div>

        <div class="panel-body">
          {#if activeLoading && !activeExt}
            <div class="empty-state">Checking…</div>
          {:else if visibleSkills.length === 0}
            <div class="empty-state">
              {activeSummary.skills.total === 0 ? 'No skills' : 'No matches'}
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
{/snippet}

{#snippet contextEditor()}
  <section class="panel context-panel" aria-label="Global context">
    <div class="panel-head">
      <div class="panel-head-left">
        <label class="panel-title" for="global-context">AGENTS.md</label>
        {#if dirty}<span class="status-note">UNSAVED</span>{/if}
        {#if overBudget}
          <span class="panel-err-chip" title="Longer prompts are trimmed in the middle">PROMPT LIMIT: 6,000 BYTES</span>
        {/if}
      </div>
      <div class="toolbar-controls">
        {#if contextError}
          <span class="error-inline" role="alert">{contextError}</span>
          <IconButton icon="refresh" label="Reload from disk and discard edits" onclick={loadContext} />
        {/if}
        <IconButton icon="save" disabled={!dirty || contextPending !== null} busy={contextPending === 'save'}
          label={contextPending === 'save' ? 'Saving context…' : 'Save context (Ctrl+S)'} onclick={saveContext} />
      </div>
    </div>
    <textarea id="global-context" bind:value={draft} spellcheck="false"
      disabled={contextBase === null || contextPending === 'load'}
      onkeydown={(event) => {
        if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === 's') {
          event.preventDefault();
          void saveContext();
        }
      }}
    ></textarea>
  </section>
{/snippet}

<style>
  .settings-view {
    flex: 1 1 auto;
    min-height: 0;
    display: flex;
    flex-direction: column;
    gap: 14px;
    padding: 8px 18px 16px;
    overflow: auto;
  }

  /* Header */
  .page-header {
    flex: 0 0 auto;
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 18px;
    min-height: 30px;
  }

  .page-header nav {
    display: flex;
    gap: 18px;
  }

  .settings-tab {
    padding: 6px 0;
    border: none;
    background: transparent;
    cursor: pointer;
    color: #85858f;
    font-size: 10.5px;
    font-weight: 700;
    letter-spacing: 0.12em;
    text-transform: uppercase;
    text-shadow: 0 -1px 0 #09090b;
    transition: color 140ms ease, text-shadow 140ms ease;
  }

  .settings-tab:hover {
    color: #d4d4d8;
  }

  .settings-tab[aria-current] {
    color: #f4f4f5;
    text-shadow: 0 0 3px #f4f4f561, 0 0 8px #a1a1aa33;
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
    width: 29px;
    height: 28px;
    display: grid;
    place-items: center;
    border: none;
    border-left: 1px solid #ffffff0d;
    border-radius: 0 8px 8px 0;
    background: transparent;
    color: #85858f;
    cursor: pointer;
    transition: color 140ms ease, background 140ms ease;
  }

  .refresh-btn svg {
    width: 14px;
    height: 14px;
  }

  .refresh-btn:disabled svg {
    animation: spin 900ms linear infinite;
  }

  @keyframes spin {
    to {
      transform: rotate(360deg);
    }
  }

  .refresh-btn:hover:not(:disabled) {
    color: var(--accent);
    background: #ffffff08;
  }

  .refresh-btn:disabled {
    color: var(--accent);
    cursor: default;
  }

  .models-band {
    flex: 0 0 auto;
    padding: 0 18px;
    border-radius: 14px;
    background: #141417;
    border: 1px solid #09090b;
    box-shadow:
      inset 0 2px 5px rgba(0, 0, 0, 0.55),
      0 1px 0 rgba(255, 255, 255, 0.08);
    transition: opacity 140ms ease;
  }

  .models-band.saving {
    opacity: 0.85;
  }

  .title-controls, .title-toggle {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 7px;
  }

  .title-toggle {
    cursor: pointer;
  }

  .title-toggle input {
    margin: 0;
    accent-color: #86efac;
    cursor: pointer;
  }

  .selector-slot[inert] {
    opacity: 0.4;
  }

  .model-group {
    display: grid;
    grid-template-columns: 230px 1fr;
    align-items: baseline;
    padding: 16px 0;
    gap: 10px;
  }

  .model-group + .model-group {
    border-top: 1px solid rgba(255, 255, 255, 0.06);
  }

  @media (max-width: 620px) {
    .model-group {
      grid-template-columns: 1fr;
    }
  }

  .group-label {
    font-size: 10px;
    font-weight: 700;
    letter-spacing: 0.12em;
    color: #a1a1aa;
    user-select: none;
  }

  .provider-default-list {
    display: flex;
    flex-direction: column;
    gap: 12px;
  }

  .selector-slot {
    display: inline-flex;
    align-items: center;
  }

  .context-panel {
    flex: 1;
  }

  .context-panel textarea {
    flex: 1;
    min-height: 0;
    padding: 16px;
    border: none;
    background: transparent;
    color: #e4e4e7;
    resize: none;
    font: 13px/1.65 Consolas, monospace;
    caret-color: #86efac;
    outline-offset: -2px;
    scrollbar-width: thin;
    scrollbar-color: #3f3f46 transparent;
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
    flex-wrap: wrap;
    align-items: center;
    gap: 6px;
  }

  .provider-tab {
    height: 30px;
    border-radius: 9px;
    border: 1px solid transparent;
    background: #141417;
    color: #71717a;
    font-size: 11.5px;
    font-weight: 600;
    display: inline-flex;
    box-shadow:
      inset 0 1px 3px rgba(0, 0, 0, 0.45),
      0 1px 0 rgba(255, 255, 255, 0.05);
    transition: color 140ms ease, border-color 140ms ease, background 140ms ease;
  }

  .provider-select {
    display: inline-flex;
    align-items: center;
    gap: 7px;
    padding: 0 10px;
    border: 0;
    border-radius: 8px 0 0 8px;
    color: inherit;
    font: inherit;
    text-shadow: inherit;
    background: transparent;
    cursor: pointer;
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

  .tab-counts {
    font-size: 10px;
    font-weight: 500;
    letter-spacing: 0.04em;
    color: #85858f;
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
    flex-wrap: wrap;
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
