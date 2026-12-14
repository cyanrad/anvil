<script lang="ts">
  import type { ChatAttachment } from '../bindings/steel/internal/store/models.js';

  let { image, onPreviewImage }: {
    image?: ChatAttachment;
    onPreviewImage: (image: ChatAttachment) => void;
  } = $props();

  let loaded = $state(false);
  let failed = $state(false);
</script>

{#if failed}
  <span class="unavailable" role="status">Preview unavailable · {image?.name}</span>
{:else}
  <div class="plate" class:loaded>
    {#if !loaded}
      <div class="exposure" role="status">
        <div class="screen" aria-hidden="true">
          <svg viewBox="0 0 480 320" preserveAspectRatio="none">
            <path d="M0 160 C80 52 160 52 240 160 S400 268 480 160 S640 52 720 160 S880 268 960 160" />
            <path d="M0 160 C80 236 160 236 240 160 S400 84 480 160 S640 236 720 160 S880 84 960 160" />
          </svg>
        </div>
        <span class="caption">{image ? 'Loading image' : 'Generating image'}</span>
      </div>
    {/if}
    {#if image}
      {@const current = image}
      <button
        type="button"
        aria-label={`Preview ${current.name}`}
        aria-haspopup="dialog"
        disabled={!loaded}
        onclick={() => onPreviewImage(current)}
      >
        <img
          src={current.url}
          alt={current.name}
          decoding="async"
          onload={() => (loaded = true)}
          onerror={() => (failed = true)}
        />
      </button>
    {/if}
  </div>
{/if}

<style>
  .plate {
    position: relative;
    isolation: isolate;
    width: min(100%, 480px);
    aspect-ratio: 3 / 2;
    border-radius: 14px;
    overflow: hidden;
  }

  .exposure, .screen {
    position: absolute;
    inset: 0;
  }

  .exposure {
    display: grid;
    place-items: center;
  }

  /* Keep the dots stationary and fade them into the chat surface. */
  .screen {
    mask-image:
      radial-gradient(ellipse 50% 50%, #000 52%, transparent 100%),
      radial-gradient(circle, #000 1px, transparent 1.55px);
    mask-size: 100% 100%, 5px 5px;
    mask-composite: intersect;
    background: rgb(255 255 255 / 6%);
  }

  .screen svg {
    width: 100%;
    height: 100%;
    fill: none;
    stroke: #eff6ff;
    stroke-width: 24;
    filter: blur(10px);
  }

  /* Each path spans two identical wavelengths for a continuous loop. */
  .screen path {
    animation: flow 6s linear infinite;
  }

  .screen path + path {
    stroke: #b5c4d6;
    stroke-width: 40;
    opacity: .55;
    animation-duration: 9s;
    animation-direction: reverse;
  }

  .caption {
    position: relative;
    padding: 8px 13px;
    border: 1px solid #09090b;
    border-radius: 7px;
    background: #19191ce8;
    box-shadow: inset 0 1px 0 #ffffff12, 0 2px 10px #0005;
    color: #e4e4e7;
    font-size: 10px;
    line-height: 1.2;
    font-weight: 600;
    text-transform: uppercase;
    letter-spacing: .14em;
  }

  button {
    display: block;
    width: 100%;
    border: 0;
    padding: 0;
    background: transparent;
    cursor: zoom-in;
  }

  button:disabled {
    position: absolute;
    visibility: hidden;
  }

  .loaded {
    aspect-ratio: auto;
    border: 1px solid #09090b;
    background: #141417;
    box-shadow: 0 1px 0 rgb(255 255 255 / 9%), 0 4px 12px rgb(0 0 0 / 16%);
  }

  .loaded:focus-within {
    outline: 2px solid #d4d4d8;
    outline-offset: 2px;
  }

  img {
    display: block;
    width: 100%;
    max-height: min(60vh, 540px);
    object-fit: contain;
  }

  .loaded img {
    animation: focus-image .58s cubic-bezier(.16, 1, .3, 1) both;
  }

  .unavailable {
    color: #a1a1aa;
    font-size: 13px;
    overflow-wrap: anywhere;
  }

  @keyframes flow {
    to { transform: translateX(-480px); }
  }

  @keyframes focus-image {
    from { filter: blur(14px); transform: scale(1.055); opacity: .32; }
    to { filter: blur(0); transform: scale(1); opacity: 1; }
  }

  @media (prefers-reduced-motion: reduce) {
    .screen path, .loaded img { animation: none; }
  }
</style>
