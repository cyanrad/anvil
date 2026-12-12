<script lang="ts">
  let { active = false }: { active?: boolean } = $props();

  // Exact 5x7 NDOT-57 dot-matrix glyphs (I is 3x7) matching the CARDIVORE reference wordmark.
  const GLYPHS: Record<string, string[]> = {
    C: [
      '.###.',
      '#...#',
      '#....',
      '#....',
      '#....',
      '#...#',
      '.###.',
    ],
    A: [
      '..#..',
      '.#.#.',
      '#...#',
      '#...#',
      '#####',
      '#...#',
      '#...#',
    ],
    R: [
      '####.',
      '#...#',
      '#...#',
      '####.',
      '#.#..',
      '#..#.',
      '#...#',
    ],
    D: [
      '####.',
      '#...#',
      '#...#',
      '#...#',
      '#...#',
      '#...#',
      '####.',
    ],
    I: [
      '###',
      '.#.',
      '.#.',
      '.#.',
      '.#.',
      '.#.',
      '###',
    ],
    V: [
      '#...#',
      '#...#',
      '#...#',
      '#...#',
      '#...#',
      '.#.#.',
      '..#..',
    ],
    O: [
      '.###.',
      '#...#',
      '#...#',
      '#...#',
      '#...#',
      '#...#',
      '.###.',
    ],
    E: [
      '#####',
      '#....',
      '#....',
      '####.',
      '#....',
      '#....',
      '#####',
    ],
  };

  const WORD = 'CARDIVORE';
  const ROWS = 7;
  const LETTER_GAP = 2;
  const PITCH = 10;
  // 8.4px carved sockets on a 10px pitch (84% fill); 7.8px LED cores sit slightly recessed inside each socket.
  const SOCKET_R = 4.2;
  const LED_R = 3.9;

  const circlePath = (cx: number, cy: number, r: number): string =>
    `M${cx - r} ${cy}a${r} ${r} 0 1 0 ${r * 2} 0a${r} ${r} 0 1 0 ${-r * 2} 0`;

  const buildWordmark = () => {
    let sockets = '';
    let leds = '';
    let cols = 0;

    for (let idx = 0; idx < WORD.length; idx++) {
      const rows = GLYPHS[WORD[idx]];
      rows.forEach((row, y) => {
        for (let x = 0; x < row.length; x++) {
          if (row[x] !== '#') continue;
          const cx = (cols + x + 0.5) * PITCH;
          const cy = (y + 0.5) * PITCH;
          sockets += circlePath(cx, cy, SOCKET_R);
          leds += circlePath(cx, cy, LED_R);
        }
      });
      cols += rows[0].length + (idx < WORD.length - 1 ? LETTER_GAP : 0);
    }

    return { sockets, leds, width: cols * PITCH, height: ROWS * PITCH };
  };

  const { sockets, leds, width, height } = buildWordmark();
</script>

<h1 class="title" class:active aria-label={WORD}>
  <svg
    class="wordmark"
    {width}
    {height}
    viewBox="0 0 {width} {height}"
    aria-hidden="true"
  >
    <defs>
      <clipPath id="cardivore-sockets">
        <path d={sockets} />
      </clipPath>
    </defs>

    <!-- Carved socket geometry matching .etched-well: bottom bevel lip, #09090b top shadow, #141417 recess floor. -->
    <path d={sockets} transform="translate(0 1)" fill="rgba(255, 255, 255, 0.1)" />
    <path d={sockets} fill="#09090b" />
    <path d={sockets} transform="translate(0 1.2)" clip-path="url(#cardivore-sockets)" fill="#141417" />

    <!-- Seated white-grey LED bulbs illuminate when the prompt box is focused. -->
    <path class="leds" d={leds} fill="#f4f4f5" />
  </svg>
</h1>

<style>
  .title {
    margin: 0 0 clamp(32px, 5vh, 48px);
    max-width: 100%;
    line-height: 0;
    user-select: none;
  }

  /* 590x70 crisp vector wordmark; scales down cleanly only when the window is narrower. */
  .wordmark {
    display: block;
    max-width: 100%;
    height: auto;
    overflow: visible;
  }

  .leds {
    opacity: 0;
    filter: drop-shadow(0 0 2px rgba(244, 244, 245, 0.85))
      drop-shadow(0 0 7px rgba(212, 212, 216, 0.5));
    transition: opacity 220ms ease;
  }

  .title.active .leds {
    opacity: 1;
  }
</style>
