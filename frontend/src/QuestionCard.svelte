<script lang="ts">
  import type { QuestionBlock, QuestionItem } from './agentMeta.js';
  import type { QuestionAnswerInput } from '../bindings/cardivore/internal/agent/models.js';

  let {
    block,
    onAnswer,
  }: {
    block: QuestionBlock;
    onAnswer?: (input: QuestionAnswerInput) => void;
  } = $props();

  let selectedByQ = $state<Record<string, string[]>>({});
  let customByQ = $state<Record<string, string>>({});
  let submitting = $state(false);

  const isPending = $derived(block.status === 'pending');

  const isSelected = (qId: string, label: string): boolean =>
    (selectedByQ[qId] ?? []).includes(label);

  const toggleOption = (q: QuestionItem, label: string): void => {
    if (!isPending || submitting) return;
    const current = selectedByQ[q.id] ?? [];
    if (q.allowMultiple) {
      const next = current.includes(label)
        ? current.filter((v) => v !== label)
        : [...current, label];
      selectedByQ = { ...selectedByQ, [q.id]: next };
    } else {
      const next = current.includes(label) ? [] : [label];
      selectedByQ = { ...selectedByQ, [q.id]: next };
    }
  };

  const hasAnyResponse = $derived(
    block.questions.some(
      (q) =>
        (selectedByQ[q.id]?.length ?? 0) > 0 || (customByQ[q.id]?.trim().length ?? 0) > 0,
    ),
  );

  const submit = (): void => {
    if (!isPending || submitting || !hasAnyResponse) return;
    submitting = true;
    const answers: Record<string, string[]> = {};
    const customText: Record<string, string> = {};
    for (const q of block.questions) {
      const sel = (selectedByQ[q.id] ?? []).filter((v) => v.trim().length > 0);
      if (sel.length > 0) answers[q.id] = sel;
      const custom = (customByQ[q.id] ?? '').trim();
      if (custom) customText[q.id] = custom;
    }
    onAnswer?.({
      questionId: block.questionId,
      answers,
      customText,
      skipped: false,
    });
  };

  const skip = (): void => {
    if (!isPending || submitting) return;
    submitting = true;
    onAnswer?.({
      questionId: block.questionId,
      answers: {},
      customText: {},
      skipped: true,
    });
  };

  const handleInputKeydown = (e: KeyboardEvent): void => {
    if (e.key === 'Enter' && (e.ctrlKey || e.metaKey || block.questions.length === 1)) {
      e.preventDefault();
      submit();
    }
  };

  const answeredValuesFor = (q: QuestionItem): string[] => {
    const out: string[] = [];
    const sel = block.answers?.[q.id] ?? [];
    for (const s of sel) {
      if (s.trim()) out.push(s);
    }
    const custom = block.customText?.[q.id]?.trim();
    if (custom) out.push(custom);
    return out;
  };
</script>

<section
  class="question-card"
  class:pending={isPending}
  class:answered={block.status === 'answered'}
  class:skipped={block.status === 'skipped'}
  aria-label={block.title || 'Agent question'}
>
  <header class="q-head">
    <div class="q-head-left">
      <span
        class="q-led"
        class:pending={isPending}
        class:answered={block.status === 'answered'}
        aria-hidden="true"
      ></span>
      <span class="q-title">{(block.title || 'INPUT REQUIRED').toUpperCase()}</span>
    </div>
    <span class="q-status">
      {#if isPending}
        WAITING FOR ANSWER
      {:else if block.status === 'answered'}
        ANSWERED
      {:else}
        SKIPPED
      {/if}
    </span>
  </header>

  <div class="q-body">
    {#each block.questions as q, qIdx (q.id)}
      <div class="q-item" class:bordered={qIdx > 0}>
        <p class="q-prompt">
          {#if block.questions.length > 1}
            <span class="q-num">{qIdx + 1}.</span>
          {/if}
          {q.prompt}
          {#if isPending && q.allowMultiple && (q.options?.length ?? 0) > 0}
            <span class="q-multi-hint">SELECT MULTIPLE</span>
          {/if}
        </p>

        {#if isPending}
          {#if q.options && q.options.length > 0}
            <div class="q-options" role="group" aria-label={q.prompt}>
              {#each q.options as opt (opt.id)}
                {@const active = isSelected(q.id, opt.label)}
                <button
                  type="button"
                  class="q-opt"
                  class:active
                  class:multi={Boolean(q.allowMultiple)}
                  disabled={submitting}
                  onclick={() => toggleOption(q, opt.label)}
                >
                  <span class="q-opt-indicator" class:square={Boolean(q.allowMultiple)} aria-hidden="true"></span>
                  <span class="q-opt-label">{opt.label}</span>
                </button>
              {/each}
            </div>
          {/if}

          <input
            type="text"
            class="q-input"
            placeholder={q.options && q.options.length > 0 ? 'Or type a custom answer...' : 'Type your answer...'}
            value={customByQ[q.id] ?? ''}
            disabled={submitting}
            oninput={(e) => {
              customByQ = { ...customByQ, [q.id]: (e.currentTarget as HTMLInputElement).value };
            }}
            onkeydown={handleInputKeydown}
          />
        {:else}
          {@const resolvedVals = answeredValuesFor(q)}
          {#if resolvedVals.length > 0}
            <div class="q-resolved-answers">
              {#each resolvedVals as ans}
                <span class="q-answer-pill">{ans}</span>
              {/each}
            </div>
          {:else if q.options && q.options.length > 0}
            <div class="q-options passive">
              {#each q.options as opt (opt.id)}
                <span class="q-opt passive">{opt.label}</span>
              {/each}
            </div>
          {/if}
        {/if}
      </div>
    {/each}

    {#if !isPending && block.note}
      <p class="q-note">{block.note}</p>
    {/if}
  </div>

  {#if isPending}
    <footer class="q-foot">
      <button type="button" class="q-btn skip" disabled={submitting} onclick={skip}>
        SKIP
      </button>
      <button
        type="button"
        class="q-btn submit"
        disabled={submitting || !hasAnyResponse}
        onclick={submit}
      >
        {submitting ? 'SENDING...' : 'SUBMIT ANSWER'}
      </button>
    </footer>
  {/if}
</section>

<style>
  .question-card {
    border-radius: 10px;
    background: #141417;
    border: 1px solid #09090b;
    box-shadow:
      inset 0 2px 5px rgba(0, 0, 0, 0.5),
      0 1px 0 rgba(255, 255, 255, 0.06);
    overflow: hidden;
  }

  .question-card.pending {
    border-color: rgba(251, 146, 60, 0.35);
    box-shadow:
      inset 0 2px 5px rgba(0, 0, 0, 0.5),
      0 0 0 1px rgba(251, 146, 60, 0.08);
  }

  .q-head {
    padding: 7px 12px;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
    border-bottom: 1px solid rgba(255, 255, 255, 0.06);
    background-image: radial-gradient(
      circle 0.65px at 50% 50%,
      rgba(255, 255, 255, 0.07) 100%,
      transparent 100%
    );
    background-size: 7px 7px;
    user-select: none;
  }

  .q-head-left {
    display: flex;
    align-items: center;
    gap: 7px;
    min-width: 0;
  }

  .q-led {
    width: 6px;
    height: 6px;
    flex: 0 0 auto;
    border-radius: 50%;
    background: #52525b;
  }

  .q-led.pending {
    background: #fb923c;
    box-shadow: 0 0 7px rgba(251, 146, 60, 0.8);
    animation: q-pulse 1.1s ease-in-out infinite;
  }

  .q-led.answered {
    background: #4ade80;
    box-shadow: 0 0 5px rgba(74, 222, 128, 0.5);
  }

  @keyframes q-pulse {
    0%,
    100% {
      opacity: 0.45;
    }
    50% {
      opacity: 1;
    }
  }

  .q-title {
    font-size: 10px;
    font-weight: 600;
    letter-spacing: 0.13em;
    color: #d4d4d8;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .q-status {
    flex: 0 0 auto;
    font-size: 9.5px;
    font-weight: 600;
    letter-spacing: 0.12em;
    color: #71717a;
  }

  .question-card.pending .q-status {
    color: #fb923c;
  }

  .question-card.answered .q-status {
    color: #4ade80;
  }

  .q-body {
    padding: 11px 12px;
    display: flex;
    flex-direction: column;
    gap: 12px;
  }

  .q-item {
    display: flex;
    flex-direction: column;
    gap: 8px;
  }

  .q-item.bordered {
    padding-top: 10px;
    border-top: 1px solid rgba(255, 255, 255, 0.05);
  }

  .q-prompt {
    margin: 0;
    font-size: 13px;
    line-height: 1.48;
    color: #e4e4e7;
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    gap: 6px;
  }

  .q-num {
    color: #71717a;
    font-variant-numeric: tabular-nums;
  }

  .q-multi-hint {
    font-size: 9px;
    font-weight: 600;
    letter-spacing: 0.12em;
    color: #71717a;
    padding: 1px 6px;
    border-radius: 4px;
    background: #1b1b20;
    border: 1px solid rgba(255, 255, 255, 0.06);
  }

  .q-options {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
  }

  .q-opt {
    display: inline-flex;
    align-items: center;
    gap: 7px;
    padding: 6px 10px;
    border-radius: 7px;
    background: #1a1a1f;
    border: 1px solid rgba(255, 255, 255, 0.08);
    color: #d4d4d8;
    font: inherit;
    font-size: 12px;
    line-height: 1.3;
    cursor: pointer;
    text-align: left;
    transition:
      background-color 130ms ease,
      border-color 130ms ease,
      color 130ms ease,
      box-shadow 130ms ease;
  }

  .q-opt:hover:not(:disabled):not(.passive) {
    background: #222228;
    border-color: rgba(255, 255, 255, 0.18);
    color: #fafafa;
  }

  .q-opt.active {
    background: #23252f;
    border-color: rgba(96, 165, 250, 0.55);
    color: #f4f4f5;
    box-shadow: 0 0 0 1px rgba(96, 165, 250, 0.18);
  }

  .q-opt.passive {
    cursor: default;
    color: #71717a;
    background: #16161a;
    border-color: rgba(255, 255, 255, 0.05);
    font-size: 11.5px;
    padding: 4px 8px;
  }

  .q-opt-indicator {
    width: 10px;
    height: 10px;
    flex: 0 0 auto;
    border-radius: 50%;
    border: 1.5px solid #52525b;
    background: transparent;
    transition: border-color 130ms ease, background-color 130ms ease, box-shadow 130ms ease;
  }

  .q-opt-indicator.square {
    border-radius: 3px;
  }

  .q-opt.active .q-opt-indicator {
    border-color: #60a5fa;
    background: #60a5fa;
    box-shadow: 0 0 6px rgba(96, 165, 250, 0.7);
  }

  .q-input {
    width: 100%;
    box-sizing: border-box;
    padding: 7px 10px;
    border-radius: 7px;
    background: #101013;
    border: 1px solid rgba(255, 255, 255, 0.08);
    box-shadow: inset 0 1px 3px rgba(0, 0, 0, 0.55);
    color: #e4e4e7;
    font: inherit;
    font-size: 12.5px;
    outline: none;
    transition: border-color 140ms ease;
  }

  .q-input::placeholder {
    color: #52525b;
  }

  .q-input:focus {
    border-color: rgba(96, 165, 250, 0.45);
  }

  .q-resolved-answers {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
  }

  .q-answer-pill {
    display: inline-flex;
    align-items: center;
    padding: 4px 9px;
    border-radius: 6px;
    background: rgba(74, 222, 128, 0.08);
    border: 1px solid rgba(74, 222, 128, 0.25);
    color: #86efac;
    font-size: 12px;
    line-height: 1.35;
  }

  .q-note {
    margin: 0;
    font-size: 11px;
    color: #71717a;
  }

  .q-foot {
    padding: 8px 12px;
    border-top: 1px solid rgba(255, 255, 255, 0.05);
    display: flex;
    align-items: center;
    justify-content: flex-end;
    gap: 8px;
    background: rgba(9, 9, 11, 0.35);
  }

  .q-btn {
    height: 26px;
    padding: 0 12px;
    border-radius: 6px;
    background: #18181c;
    border: 1px solid rgba(255, 255, 255, 0.09);
    font-size: 10px;
    font-weight: 600;
    letter-spacing: 0.12em;
    cursor: pointer;
    transition:
      color 140ms ease,
      border-color 140ms ease,
      background-color 140ms ease,
      text-shadow 140ms ease;
  }

  .q-btn:disabled {
    opacity: 0.42;
    cursor: default;
  }

  .q-btn.skip {
    color: #a1a1aa;
  }

  .q-btn.skip:hover:not(:disabled) {
    color: #e4e4e7;
    border-color: rgba(255, 255, 255, 0.18);
  }

  .q-btn.submit {
    color: #60a5fa;
    border-color: rgba(96, 165, 250, 0.32);
  }

  .q-btn.submit:hover:not(:disabled) {
    color: #93c5fd;
    background: #1e222d;
    border-color: rgba(96, 165, 250, 0.6);
    text-shadow: 0 0 6px rgba(96, 165, 250, 0.55);
  }
</style>
