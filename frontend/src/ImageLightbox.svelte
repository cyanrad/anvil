<script lang="ts">
  import type { ChatAttachment } from '../bindings/steel/internal/store/models.js';
  import IconButton from './IconButton.svelte';

  let { attachment, onClose }: { attachment: Pick<ChatAttachment, 'name' | 'url'>; onClose: () => void } = $props();

  const levels = [0.25, 0.5, 0.75, 1, 1.25, 1.5, 2, 3, 4, 6, 8];
  const fit = levels.indexOf(1);
  let level = $state(fit);
  const scale = $derived(levels[level]);
  let dialog: HTMLDialogElement;
  let stage: HTMLDivElement;
  let image: HTMLImageElement;
  let width = $state(0);
  let height = $state(0);
  let imageWidth = $state(0);
  let imageHeight = $state(0);
  let x = $state(0);
  let y = $state(0);
  let drag = $state<{ id: number; x: number; y: number } | null>(null);
  let backdropDown = false;

  const limitX = $derived(Math.max(0, (imageWidth * scale - width) / 2));
  const limitY = $derived(Math.max(0, (imageHeight * scale - height) / 2));
  const clamp = (value: number, limit: number) => Math.max(-limit, Math.min(value, limit));
  const panX = $derived(clamp(x, limitX));
  const panY = $derived(clamp(y, limitY));

  function close() {
    dialog.close();
    onClose();
  }

  function zoom(next: number, anchorX = 0, anchorY = 0) {
    if (next < 0 || next >= levels.length || next === level) return;
    // Keep the image point under the cursor stationary until an edge is reached.
    const ratio = levels[next] / scale;
    x = anchorX + (panX - anchorX) * ratio;
    y = anchorY + (panY - anchorY) * ratio;
    level = next;
    drag = null;
  }

  function wheel(event: WheelEvent) {
    event.preventDefault();
    if (!event.deltaY) return;
    const rect = stage.getBoundingClientRect();
    zoom(level - Math.sign(event.deltaY), event.clientX - rect.left - width / 2, event.clientY - rect.top - height / 2);
  }

  function startDrag(event: PointerEvent) {
    if (event.button !== 0 || !event.isPrimary) return;
    backdropDown = event.target === stage || event.target === dialog;
    if (event.target !== image || !(limitX || limitY)) return;
    image.setPointerCapture(event.pointerId);
    drag = { id: event.pointerId, x: event.clientX - panX, y: event.clientY - panY };
  }

  function move(event: PointerEvent) {
    if (drag?.id !== event.pointerId) return;
    x = event.clientX - drag.x;
    y = event.clientY - drag.y;
  }

  function show(node: HTMLDialogElement) {
    node.showModal();
    const keydown = (event: KeyboardEvent) => {
      // Escape belongs to this dialog, not the chat editor underneath it.
      event.stopPropagation();
      if (event.altKey) return;
      switch (event.key) {
        case '+': case '=': zoom(level + 1); break;
        case '-': zoom(level - 1); break;
        case '0': zoom(fit); break;
        case 'ArrowLeft': x = panX + 48; break;
        case 'ArrowRight': x = panX - 48; break;
        case 'ArrowUp': y = panY + 48; break;
        case 'ArrowDown': y = panY - 48; break;
        default: return;
      }
      event.preventDefault();
    };
    node.addEventListener('keydown', keydown);
    return { destroy: () => node.removeEventListener('keydown', keydown) };
  }
</script>

<dialog
  bind:this={dialog}
  use:show
  aria-label={`Image preview: ${attachment.name}`}
  oncancel={(event) => {
    event.preventDefault();
    close();
  }}
  onwheel={wheel}
  onpointerdown={startDrag}
  onpointermove={move}
  onlostpointercapture={() => (drag = null)}
  onpointerup={(event) => {
    if (backdropDown && (event.target === stage || event.target === dialog)) close();
    backdropDown = false;
  }}
>
  <div class="stage" bind:this={stage} bind:clientWidth={width} bind:clientHeight={height}>
    <img
      bind:this={image}
      bind:offsetWidth={imageWidth}
      bind:offsetHeight={imageHeight}
      src={attachment.url}
      alt={attachment.name}
      draggable="false"
      class:pannable={limitX > 0 || limitY > 0}
      class:dragging={drag !== null}
      style:transform={`translate(${panX}px, ${panY}px) scale(${scale})`}
    />
  </div>
  <div class="controls">
    <span class="name" title={attachment.name}>{attachment.name}</span>
    <IconButton led icon="remove" label="Zoom out (-)" disabled={level === 0} onclick={() => zoom(level - 1)} />
    <output aria-label="Zoom relative to fit">{scale * 100}%</output>
    <IconButton led icon="add" label="Zoom in (+)" disabled={level === levels.length - 1} onclick={() => zoom(level + 1)} />
    <IconButton led icon="reset" label="Reset to fit (0)" onclick={() => zoom(fit)} />
    <IconButton led icon="close" label="Close preview (Esc)" onclick={close} />
  </div>
</dialog>

<style>
  dialog {
    width: 100%;
    height: 100%;
    max-width: none;
    max-height: none;
    padding: 16px 0;
    border: none;
    background: transparent;
    color: #e4e4e7;
    overflow: hidden;
    user-select: none;
    cursor: zoom-out;
  }

  dialog[open] {
    display: grid;
    grid-template-rows: minmax(0, 1fr) auto;
    gap: 12px;
  }

  dialog::backdrop {
    background: rgba(9, 9, 11, 0.82);
    backdrop-filter: blur(6px);
  }

  .stage {
    display: grid;
    grid-template: 100% / 100%;
    place-items: center;
    overflow: hidden;
    touch-action: none;
  }

  img {
    max-width: 90%;
    max-height: 95%;
    cursor: default;
    box-shadow: 0 12px 40px #0008;
  }

  .pannable { cursor: grab; }
  .dragging { cursor: grabbing; }

  .controls {
    justify-self: center;
    max-width: 95vw;
    display: flex;
    align-items: center;
    gap: 4px;
    padding: 4px 6px 4px 14px;
    border-radius: 10px;
    background: #18181b;
    box-shadow: 0 0 0 1px #ffffff14, 0 4px 18px #0006;
    font-size: 12px;
    cursor: default;
  }

  .name {
    max-width: 45vw;
    margin-right: 8px;
    overflow: hidden;
    white-space: nowrap;
    text-overflow: ellipsis;
    color: #a1a1aa;
  }

  output {
    width: 5ch;
    text-align: center;
    font-variant-numeric: tabular-nums;
  }
</style>
