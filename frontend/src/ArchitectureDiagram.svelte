<script module lang="ts">
  import { SvelteMap } from 'svelte/reactivity';
  import { GenerateProjectDiagram } from '../bindings/steel/internal/agent/runner.js';

  // The runner owns the inspection. Keep its status outside the disposable
  // canvas so navigation never loses a request or starts a duplicate.
  const jobs = new SvelteMap<string, { busy: string; error: string }>();

  async function generate(projectId: string, runId = '') {
    if (jobs.get(projectId)?.busy) return;
    jobs.set(projectId, { busy: runId ? 'Reviewing changes…' : 'Inspecting project…', error: '' });
    try {
      await GenerateProjectDiagram(projectId, runId);
      jobs.delete(projectId);
    } catch (err) {
      jobs.set(projectId, { busy: '', error: String(err) });
    }
  }
</script>

<script lang="ts">
  import { onMount, tick } from 'svelte';
  import { Events } from '@wailsio/runtime';
  import { GetProjectDiagram, SaveProjectDiagram } from '../bindings/steel/internal/store/store.js';
  import type { DiagramNode, DiagramEdge, ProjectDiagram } from '../bindings/steel/internal/store/models.js';
  import { card, connector, fit, layout, type Positions } from './diagramLayout.js';

  let { projectId, onClose }: { projectId: string; onClose: () => void } = $props();
  let diagram = $state<ProjectDiagram>();
  const nodes = $derived(diagram?.graph.nodes ?? []);
  const edges = $derived(diagram?.graph.edges ?? []);
  const pending = $derived(diagram?.pending ?? []);
  let error = $state('');
  let saving = $state(false);
  const job = $derived(jobs.get(projectId));
  const busy = $derived(saving ? 'Saving…' : job?.busy ?? '');
  let positions = $state<Positions>({});
  let view = $state({ x: 0, y: 0, scale: 1 });
  let width = $state(0), height = $state(0);
  let stage: HTMLDivElement;
  let dialog: HTMLDialogElement;
  let loadSeq = 0;
  let drag: { pointer: number; id: string; x: number; y: number; moved: boolean } | null = null;
  let suppressClick = false;
  let focused = $state('');
  const lines = $derived(edges.map(e => connector(
    positions[e.from], positions[e.to], edges.some(r => r.from === e.to && r.to === e.from),
  )));
  const storageKey = () => `steel.diagram.layout.${projectId}`;

  function readPositions(): Positions {
    try { return JSON.parse(localStorage.getItem(storageKey()) ?? '{}') ?? {}; }
    catch { return {}; }
  }

  function storePositions() {
    try { localStorage.setItem(storageKey(), JSON.stringify(positions)); }
    catch { error = 'Could not remember this layout on this device.'; }
  }

  function fitView() {
    view = fit(positions, width, height);
  }

  function arrange() {
    positions = layout(nodes, edges);
    storePositions();
    fitView();
  }

  async function reload() {
    const seq = ++loadSeq;
    try {
      const next = await GetProjectDiagram(projectId);
      if (seq !== loadSeq) return;
      const changed = next.revision !== diagram?.revision;
      diagram = next;
      if (changed) {
        positions = layout(next.graph.nodes ?? [], next.graph.edges ?? [], readPositions());
        await tick();
        fitView();
      }
    } catch (err) {
      if (seq === loadSeq) error = String(err);
    }
  }

  // Fetch on mount and when a background request settles, even if its
  // diagram_changed event arrived while the panel was closed.
  $effect(() => {
    void job;
    void reload();
  });

  onMount(() => {
    const off = Events.On('agent:stream', event => {
      const ev = event.data as { kind: string; projectId?: string };
      if (ev.kind === 'diagram_changed' && ev.projectId === projectId) void reload();
    });
    const observer = new ResizeObserver(() => fitView());
    observer.observe(stage);
    return () => { off(); observer.disconnect(); loadSeq++; };
  });

  function zoom(factor: number, x = width / 2, y = height / 2) {
    const scale = Math.min(2.5, Math.max(0.08, view.scale * factor));
    const ratio = scale / view.scale;
    view = { scale, x: x - (x - view.x) * ratio, y: y - (y - view.y) * ratio };
  }

  function wheel(e: WheelEvent) {
    if (!nodes.length) return;
    e.preventDefault();
    const rect = stage.getBoundingClientRect();
    zoom(e.deltaY > 0 ? 0.9 : 1.1, e.clientX - rect.left, e.clientY - rect.top);
  }

  function startDrag(e: PointerEvent) {
    if (!nodes.length || e.button !== 0 || !(e.target instanceof Element)) return;
    const target = e.target.closest('button');
    if (target && !target.dataset.node) return;
    suppressClick = false;
    (target ?? stage).setPointerCapture(e.pointerId);
    drag = { pointer: e.pointerId, id: target?.dataset.node ?? '', x: e.clientX, y: e.clientY, moved: false };
  }

  function move(e: PointerEvent) {
    if (!drag || drag.pointer !== e.pointerId || !e.buttons) return;
    const dx = e.clientX - drag.x, dy = e.clientY - drag.y;
    if (!drag.moved && Math.hypot(dx, dy) < 4) return;
    drag.moved = true;
    drag.x = e.clientX;
    drag.y = e.clientY;
    const point = positions[drag.id];
    if (point) {
      positions = { ...positions, [drag.id]: { x: point.x + dx / view.scale, y: point.y + dy / view.scale } };
    } else {
      view.x += dx;
      view.y += dy;
    }
  }

  function endDrag() {
    suppressClick = !!drag?.moved;
    if (drag?.moved && drag.id) storePositions();
    drag = null;
  }

  let editing = $state<'node' | 'edge'>('node');
  let editIndex = $state(-1);
  let editRevision = $state(0);
  let node = $state<DiagramNode>({ id: '', label: '', role: '', paths: [] });
  let paths = $state('');
  let edge = $state<DiagramEdge>({ from: '', to: '', label: '' });
  let formError = $state('');
  let confirmDelete = $state(false);

  function edit(kind: 'node' | 'edge', index = -1) {
    if (busy || !diagram) return;
    editing = kind;
    editIndex = index;
    editRevision = diagram.revision;
    formError = '';
    confirmDelete = false;
    if (kind === 'node') {
      node = index < 0 ? { id: '', label: '', role: '', paths: [] } : { ...nodes[index] };
      paths = (node.paths ?? []).join('\n');
    } else {
      edge = index < 0 ? { from: nodes[0].id, to: nodes[1].id, label: '' } : { ...edges[index] };
    }
    dialog.showModal();
  }

  async function save(remove = false) {
    if (busy) return;
    if (remove && !confirmDelete) { confirmDelete = true; return; }
    if (diagram?.revision !== editRevision) {
      formError = 'The diagram changed. Reopen this editor to see the latest version.';
      return;
    }
    const nextNodes = [...nodes];
    let nextEdges = [...edges];
    if (editing === 'node') {
      if (remove) {
        nextNodes.splice(editIndex, 1);
        nextEdges = edges.filter(e => e.from !== node.id && e.to !== node.id);
      } else {
        const id = node.id || crypto.randomUUID().slice(0, 8);
        nextNodes[editIndex < 0 ? nodes.length : editIndex] = {
          ...node, id, paths: paths.split('\n').map(p => p.trim()).filter(Boolean),
        };
      }
    } else if (remove) {
      nextEdges.splice(editIndex, 1);
    } else {
      nextEdges[editIndex < 0 ? edges.length : editIndex] = { ...edge };
    }
    saving = true;
    try {
      await SaveProjectDiagram(projectId, editRevision, { nodes: nextNodes, edges: nextEdges });
      dialog.close();
      jobs.delete(projectId);
      error = '';
      await reload();
    } catch (err) {
      formError = String(err);
    } finally {
      saving = false;
    }
  }
</script>

<div class="shell">
  <header>
    <button onclick={onClose} title="Return to documentation (Esc)">← Docs</button>
    <h2>Architecture</h2>
    {#if diagram?.revision}
      <small>REV {diagram.revision}</small>
      <div class="actions">
        <button disabled={!!busy} onclick={() => edit('node')}>+ Component</button>
        <button disabled={!!busy || nodes.length < 2} onclick={() => edit('edge')}>+ Connection</button>
      </div>
    {/if}
  </header>
  {#if error || job?.error}
    <div class="notice" role="alert">{error || job?.error}
      <button onclick={() => { error = ''; if (job?.error) jobs.delete(projectId); else void reload(); }}>Reload</button>
    </div>
  {/if}
  {#each pending as review (review.runId)}
    <div class="notice">
      <span title={review.workDir}>Review pending · {review.paths?.join(', ')}</span>
      <button disabled={!!busy} onclick={() => void generate(projectId, review.runId)}>Retry review</button>
    </div>
  {/each}
  <div
    class="stage" role="group" aria-label="Architecture canvas"
    bind:this={stage} bind:clientWidth={width} bind:clientHeight={height}
    onwheel={wheel} onpointerdown={startDrag} onpointermove={move}
    onpointerup={endDrag} onpointercancel={endDrag}
    style:background-position={`${view.x}px ${view.y}px`}
    style:background-size={`${Math.max(8, 22 * view.scale)}px ${Math.max(8, 22 * view.scale)}px`}
  >
    {#if !diagram}
      <p class="empty">{error ? 'Unable to load architecture.' : 'Loading architecture…'}</p>
    {:else if !diagram.revision}
      <div class="empty">
        <svg width="150" height="76" viewBox="0 0 150 76" stroke="currentColor" fill="#202025" aria-hidden="true">
          <path d="M38 38H55Q61 38 61 32V20Q61 14 67 14H111M61 32V56Q61 62 67 62H111" fill="none" stroke-dasharray="4 3" />
          <rect x="2" y="25" width="36" height="26" rx="5"/><rect x="111" y="1" width="36" height="26" rx="5"/>
          <rect x="111" y="49" width="36" height="26" rx="5"/><circle cx="61" cy="38" r="4" fill="currentColor"/>
        </svg>
        <h3>Map the project</h3>
        {#if job?.busy}
          <p role="status">You can leave this page. Your agent will keep mapping the project in the background.</p>
        {:else}
          <p>Your default agent can inspect the source and map the main components, data stores and connections. Once saved, agents review changes against this diagram.</p>
        {/if}
        <button class="primary" disabled={!!busy} onclick={() => void generate(projectId)}>{busy || 'Generate diagram'}</button>
        <button disabled={!!busy} onclick={() => edit('node')}>Start manually</button>
      </div>
    {:else}
      <div class="plane" style:transform={`translate(${view.x}px,${view.y}px) scale(${view.scale})`}>
        <svg class="wires" aria-hidden="true">
          <defs>
            <marker id="arch-arrow" markerWidth="7" markerHeight="7" refX="6" refY="3.5" orient="auto">
              <path d="M0 0L7 3.5L0 7Z" fill="#a1a1aa" />
            </marker>
          </defs>
          {#each edges as e, i}
            <path d={lines[i].path} stroke={focused === e.from || focused === e.to ? '#fbbf72' : '#777781'} stroke-width="1.7" fill="none" marker-end="url(#arch-arrow)" />
          {/each}
        </svg>
        {#each edges as e, i}
          {@const line = lines[i]}
          <button
            class="link" class:highlight={focused === e.from || focused === e.to}
            style:left={`${line.x}px`} style:top={`${line.y}px`}
            title={`${e.from} → ${e.to}: ${e.label}`} onclick={() => edit('edge', i)}
          >{e.label}</button>
        {/each}
        {#each nodes as n, i (n.id)}
          <button
            class="component" data-node={n.id}
            style:width={`${card.w}px`} style:height={`${card.h}px`}
            style:left={`${positions[n.id].x}px`} style:top={`${positions[n.id].y}px`}
            title={`${n.label} — ${n.role}\n${n.paths?.join('\n') || 'External'}\nDrag to move · Click to edit`}
            onpointerenter={() => (focused = n.id)} onpointerleave={() => (focused = '')}
            onfocus={() => (focused = n.id)} onblur={() => (focused = '')}
            onclick={(e) => {
              if (!e.detail || !suppressClick) edit('node', i);
            }}
          >
            <small><i></i>{n.paths?.[0] ?? 'External'}{(n.paths?.length ?? 0) > 1 ? ` +${n.paths!.length - 1}` : ''}</small>
            <strong>{n.label}</strong>
            <span>{n.role}</span>
          </button>
        {/each}
      </div>
    {/if}
  </div>
  {#if diagram?.revision}
    <footer>
      <small aria-live="polite">{busy || `${nodes.length} components · ${edges.length} connections`}</small>
      <div class="actions">
        <button onclick={arrange} title="Reset saved positions">Auto layout</button>
        <button onclick={() => zoom(0.8)} aria-label="Zoom out">−</button>
        <button onclick={fitView} title="Fit diagram">Fit · {Math.round(view.scale * 100)}%</button>
        <button onclick={() => zoom(1.25)} aria-label="Zoom in">+</button>
      </div>
    </footer>
  {/if}
</div>

<dialog bind:this={dialog} aria-label="Edit architecture">
  <form onsubmit={(e) => { e.preventDefault(); void save(); }}>
    <h2>{editIndex < 0 ? 'Add' : 'Edit'} {editing === 'node' ? 'component' : 'connection'}</h2>
    {#if editing === 'node'}
      <label>Name<input required bind:value={node.label} placeholder="API gateway" /></label>
      <label>Responsibility<textarea required rows="3" bind:value={node.role} placeholder="Routes client requests to services"></textarea></label>
      <label>Source paths<textarea rows="3" bind:value={paths} placeholder="src/gateway"></textarea></label>
      <span>One project-relative file or directory per line. Leave blank for external systems.</span>
    {:else}
      <label>From<select bind:value={edge.from}>{#each nodes as n}<option value={n.id}>{n.label}</option>{/each}</select></label>
      <label>To<select bind:value={edge.to}>{#each nodes as n}<option value={n.id}>{n.label}</option>{/each}</select></label>
      <label>Connection<input required bind:value={edge.label} placeholder="HTTPS / JSON" /></label>
    {/if}
    {#if formError}<span role="alert">{formError}</span>{/if}
    {#if confirmDelete && editing === 'node'}<span>Removal also deletes all connections to this component.</span>{/if}
    <footer>
      {#if editIndex >= 0 && (editing === 'edge' || nodes.length > 1)}
        <button type="button" class="remove" disabled={!!busy} onclick={() => void save(true)}>{confirmDelete ? 'Confirm removal' : 'Remove'}</button>
      {/if}
      <div class="actions">
        <button type="button" onclick={() => dialog.close()}>Cancel</button>
        <button class="primary" disabled={!!busy}>Save</button>
      </div>
    </footer>
  </form>
</dialog>

<style>
  .shell {
    display: flex; flex-direction: column; width: 100%; min-height: 0;
    color: #e4e4e7; border: 1px solid #09090b; border-radius: 12px;
    background: #1d1d21; box-shadow: inset 0 1px #ffffff0f; overflow: hidden;
  }
  header, footer, .actions, .notice { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; }
  header, footer { padding: 10px 12px; }
  .actions { margin-left: auto; gap: 5px; }
  h2, h3, p { margin: 0; }
  h2 { font-size: 16px; letter-spacing: -.025em; }
  small { font: 11px/1.4 Consolas, monospace; color: #a1a1aa; }
  button {
    color: #d4d4d8; font-size: 12px; font-weight: 550; background: #29292f;
    border: 1px solid #414149; border-radius: 6px; padding: 6px 10px; cursor: pointer;
    box-shadow: 0 1px 2px #0005, inset 0 1px #ffffff09;
  }
  button:hover:not(:disabled), button:focus-visible { color: white; border-color: #85858e; }
  button:disabled { opacity: .5; cursor: default; }
  button.primary { color: #18181b; background: #fafafa; border-color: white; }
  button.primary:hover:not(:disabled) { background: #fbbf72; color: #18181b; }
  .notice { padding: 8px 12px; background: #362b20; color: #fed7aa; font-size: 12px; }
  .notice span { flex: 1; overflow: hidden; white-space: nowrap; text-overflow: ellipsis; }
  .stage {
    flex: 1; min-height: 0; overflow: hidden; position: relative; user-select: none;
    touch-action: none; cursor: grab; background-color: #131316;
    background-image: radial-gradient(circle, #34343b .85px, transparent 1px);
    box-shadow: inset 0 1px 6px #000a, 0 1px #ffffff0a;
  }
  .stage:active, .component:active { cursor: grabbing; }
  .empty { position: absolute; inset: 0; margin: auto; width: min(390px, 90%); height: fit-content; text-align: center; cursor: default; }
  .empty svg { color: #e3b577; }
  .empty h3 { margin: 16px 0 8px; font-size: 23px; letter-spacing: -.04em; }
  .empty p { font-size: 14px; line-height: 1.6; color: #a1a1aa; margin-bottom: 20px; }
  .empty button { margin: 3px; padding: 9px 13px; }
  .plane, .wires { position: absolute; inset: 0; width: 1px; height: 1px; overflow: visible; transform-origin: 0 0; }
  .wires { pointer-events: none; }
  .component, .link { position: absolute; transform: translate(-50%, -50%); }
  .component {
    text-align: left; padding: 12px 15px; border-radius: 10px; cursor: grab;
    background: linear-gradient(#28282e, #1e1e23); border-color: #50505a;
    box-shadow: inset 0 1px #ffffff0c, 0 5px 14px #0005; overflow: hidden;
  }
  .component:hover, .component:focus-visible { z-index: 2; outline: 1px solid #fbbf72; }
  .component small, .component strong, .link { display: block; overflow: hidden; white-space: nowrap; text-overflow: ellipsis; }
  .component i { display: inline-block; width: 6px; height: 6px; border-radius: 50%; margin: 0 7px 1px 0; background: #fbbf72; box-shadow: 0 0 6px #fbbf7240; }
  .component strong { margin: 6px 0 4px; font-size: 16px; color: #fafafa; }
  .component span { display: -webkit-box; line-clamp: 2; -webkit-line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden; color: #b4b4be; font-weight: 400; line-height: 1.35; }
  .link { max-width: 132px; padding: 4px 7px; font: 11px Consolas, monospace; background: #17171b; border-color: #38383f; }
  .link.highlight, .link:focus-visible { color: #fbbf72; z-index: 1; }
  dialog { width: min(400px, 92vw); color: #e4e4e7; background: #202025; border: 1px solid #414149; border-radius: 14px; padding: 22px; box-shadow: 0 20px 60px #0009; }
  dialog::backdrop { background: #09090b99; }
  form, label { display: grid; gap: 14px; }
  label { gap: 5px; font-size: 13px; }
  input, textarea, select { font-size: 14px; padding: 9px; background: #141417; border: 1px solid #393941; border-radius: 6px; color: #fafafa; resize: vertical; }
  form footer { padding: 6px 0 0; }
  form span { font-size: 12px; color: #b4b4be; }
  .remove, form [role=alert] { color: #fca5a5; }
</style>
