<script lang="ts">
  import { onMount } from 'svelte';
  import type { ChatAttachment } from '../bindings/steel/internal/store/models.js';
  import type { mountViewer } from './modelViewer.js';

  let { model }: { model: ChatAttachment } = $props();
  let host: HTMLDivElement;
  let viewer = $state.raw<Awaited<ReturnType<typeof mountViewer>>>();
  let visible = $state(false);
  let wireframe = $state(false);
  let error = $state('');
  let retry = $state(0);

  onMount(() => {
    // Limit WebGL contexts in long conversations, including hidden project tabs.
    const observer = new IntersectionObserver(([entry]) => {
      visible = entry.isIntersecting;
    }, { rootMargin: '320px' });
    observer.observe(host);
    return () => observer.disconnect();
  });

  $effect(() => {
    if (!visible) return;
    const { url, mimeType } = model;
    const controller = new AbortController();
    const { signal } = controller;
    void retry;
    error = '';
    void import('./modelViewer.js').then(async ({ mountViewer }) => {
      if (signal.aborted) return;
      const current = await mountViewer(host, url, mimeType, signal);
      if (signal.aborted) return;
      current.wireframe(wireframe);
      viewer = current;
    }).catch((cause) => {
      if (signal.aborted) return;
      error = cause instanceof Error && cause.name === 'PreviewError'
        ? cause.message : 'Could not open this model. Try an uncompressed, self-contained GLB.';
    });
    return () => {
      controller.abort();
      viewer = undefined;
    };
  });

  function toggleWireframe() {
    wireframe = !wireframe;
    viewer?.wireframe(wireframe);
  }
</script>

<section class="model-card" aria-label={`3D preview of ${model.name}`}>
  <header>
    <svg viewBox="0 0 24 24" aria-hidden="true">
      <path d="m12 2 9 5v10l-9 5-9-5V7zM3 7l9 5 9-5M12 12v10" />
    </svg>
    <span class="filename" title={model.name}>{model.name}</span>
    <span class="format">3D  /  {model.fileName.split('.').pop()?.toUpperCase()}</span>
  </header>
  <div class="stage">
    <div class="viewport" bind:this={host}></div>
    {#if !viewer}
      <div class="status" role="status">
        {error || 'Loading model…'}
        {#if error}
          <button type="button" onclick={() => retry++}>Retry</button>
        {/if}
      </div>
    {/if}
  </div>
  <footer>
    <span class="hint">Drag to orbit · Ctrl + scroll to zoom</span>
    <div class="tools">
      <button type="button" title="Rotate left" aria-label="Rotate left" disabled={!viewer} onclick={() => viewer?.rotate(Math.PI / 8)}>
        <svg viewBox="0 0 20 20" aria-hidden="true"><path d="M7 6 3 10l4 4M4 10h12" /></svg>
      </button>
      <button type="button" title="Rotate right" aria-label="Rotate right" disabled={!viewer} onclick={() => viewer?.rotate(-Math.PI / 8)}>
        <svg viewBox="0 0 20 20" aria-hidden="true"><path d="m13 6 4 4-4 4M16 10H4" /></svg>
      </button>
      <button type="button" title="Zoom out" aria-label="Zoom out" disabled={!viewer} onclick={() => viewer?.zoomOut()}>
        <svg viewBox="0 0 20 20" aria-hidden="true"><path d="M4 10h12" /></svg>
      </button>
      <button type="button" title="Zoom in" aria-label="Zoom in" disabled={!viewer} onclick={() => viewer?.zoomIn()}>
        <svg viewBox="0 0 20 20" aria-hidden="true"><path d="M4 10h12M10 4v12" /></svg>
      </button>
      <button type="button" title="Wireframe" aria-label="Wireframe" aria-pressed={wireframe} disabled={!viewer} onclick={toggleWireframe}>
        <svg viewBox="0 0 20 20" aria-hidden="true"><path d="M10 2 2 16h16L10 2Zm0 0v9l-8 5m8-5 8 5" /></svg>
      </button>
      <button type="button" title="Reset view" aria-label="Reset view" disabled={!viewer} onclick={() => viewer?.reset()}>
        <svg viewBox="0 0 20 20" aria-hidden="true"><path d="M3 3v5h5M3 8a7 7 0 1 1 1 6" /></svg>
      </button>
    </div>
  </footer>
</section>

<style>
  .model-card {
    container-type: inline-size;
    width: min(100%, 660px);
    overflow: hidden;
    color: #e4e4e7;
    border-radius: 13px;
    border: 1px solid #0b0b0d;
    background: linear-gradient(#29292d, #1d1d20);
    box-shadow: inset 0 1px #ffffff12, 0 1px #ffffff0d;
  }
  header, footer, .tools, button {
    display: flex;
    align-items: center;
  }
  header, footer { gap: 9px; padding: 9px 13px; }
  .filename {
    font-size: 12px;
    font-weight: 500;
    white-space: nowrap;
    text-overflow: ellipsis;
    overflow: hidden;
  }
  .format {
    margin-left: auto;
    flex: none;
    font: 10px monospace;
    letter-spacing: .1em;
    color: #a1a1aa;
  }
  svg {
    width: 17px;
    height: 17px;
    flex: none;
    fill: none;
    stroke: currentColor;
    stroke-linecap: round;
    stroke-linejoin: round;
    stroke-width: 1.45;
  }
  .stage {
    position: relative;
    height: clamp(215px, 58cqw, 360px);
    background:
      radial-gradient(circle, #ffffff0d .8px, transparent 1px) center / 14px 14px,
      radial-gradient(ellipse at 50% 35%, #30333b, #151519 85%);
    box-shadow: inset 0 1px 4px #000a, 0 1px #ffffff0c;
  }
  .viewport, .status { position: absolute; inset: 0; }
  .viewport :global(canvas) {
    width: 100%;
    height: 100%;
    display: block;
    cursor: grab;
  }
  .viewport :global(canvas:active) { cursor: grabbing; }
  .status {
    display: grid;
    place-items: center;
    align-content: center;
    gap: 12px;
    padding: 20px;
    text-align: center;
    color: #d4d4d8;
    font-size: 12px;
  }
  footer { padding: 6px 9px 6px 13px; justify-content: space-between; }
  .hint { font-size: 11px; color: #aaaab4; }
  .tools { gap: 3px; }
  button {
    border-radius: 6px;
    height: 28px;
    min-width: 28px;
    padding: 0 6px;
    border: 0;
    background: transparent;
    color: #c4c4cc;
    justify-content: center;
    cursor: pointer;
  }
  button:disabled { opacity: .36; cursor: default; }
  button:enabled:hover, .status button { color: white; background: #ffffff10; }
  button[aria-pressed='true'] { background: #101013; color: white; box-shadow: 0 1px #ffffff1c; }
  button:focus-visible { outline: 1px solid #fafafa; }
  @container (max-width: 395px) {
    .hint { display: none; }
    footer { justify-content: center; }
  }
</style>
