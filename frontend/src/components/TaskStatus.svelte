<script>
  import { onDestroy } from 'svelte';
  import { api } from '../lib/api.js';
  import { addToast, currentTaskName, logEntries, taskActivity, taskRunning, taskStage } from '../lib/stores.js';
  import { formatKeyedMessage, t, uiLocale } from '../lib/i18n/index.js';

  export let compact = false;

  let nowMs = Date.now();
  let timer = null;
  let logsOpen = false;
  let stopping = false;

  function startTicker() {
    if (timer) return;
    nowMs = Date.now();
    timer = setInterval(() => {
      nowMs = Date.now();
    }, 1000);
  }

  function stopTicker() {
    if (timer) {
      clearInterval(timer);
      timer = null;
    }
  }

  $: if ($taskRunning) {
    startTicker();
  } else {
    stopTicker();
    logsOpen = false;
    stopping = false;
  }

  onDestroy(stopTicker);

  function fmtElapsed(ms) {
    const totalSec = Math.max(0, Math.floor(ms / 1000));
    const mins = Math.floor(totalSec / 60);
    const secs = totalSec % 60;
    return `${mins}:${String(secs).padStart(2, '0')}`;
  }

  $: startedAt = $taskActivity?.started_at_ms || nowMs;
  $: lastAct = $taskActivity?.last_activity_ms || startedAt;
  $: elapsedText = fmtElapsed(nowMs - startedAt);
  $: silentSeconds = Math.max(0, Math.floor((nowMs - lastAct) / 1000));
  $: llmState = $taskActivity?.llm_state || 'idle';
  $: isStalled = silentSeconds >= 15;

  $: stageText = (() => {
    const st = $taskStage;
    if (st?.key) {
      const formatted = formatKeyedMessage(st.key, st.args || [], $uiLocale);
      if (formatted && formatted !== st.key) return formatted;
    }
    if (st) {
      return $uiLocale === 'en' ? (st.msg_en || st.msg) : (st.msg || st.msg_en);
    }
    return $currentTaskName || $t('app.aiThinking');
  })();

  $: stateText = (() => {
    if (isStalled) return $t('activity.stalled', { s: silentSeconds });
    if (llmState === 'reasoning') return $t('activity.reasoning');
    if (llmState === 'generating') return $t('activity.generating');
    if (llmState === 'prefill') return $t('activity.prefill');
    return $t('activity.idle');
  })();

  $: dotClass = isStalled
    ? 'bg-warning animate-pulse'
    : llmState === 'reasoning' || llmState === 'generating'
      ? 'bg-success animate-pulse'
      : 'bg-warning animate-pulse';

  $: recentLogs = ($logEntries || []).slice(-12);

  async function stopTask() {
    if (stopping) return;
    stopping = true;
    try {
      await api('POST', '/api/task/stop');
      addToast($t('chat.toast.stopping'), 'info');
    } catch (e) {
      stopping = false;
      addToast(e.message, 'error');
    }
  }
</script>

{#if $taskRunning}
  {#if compact}
    <div class="relative flex items-center gap-1.5 rounded-lg border border-base-content/15 bg-base-100 px-2 py-1 text-xs min-w-0 max-w-full">
      <button
        type="button"
        class="flex items-center gap-1.5 min-w-0 text-left hover:opacity-85 cursor-pointer"
        aria-expanded={logsOpen}
        title={$t('activity.logs')}
        on:click={() => logsOpen = !logsOpen}
      >
        <span class="w-2 h-2 rounded-full shrink-0 {dotClass}"></span>
        <span class="font-medium truncate max-w-[16rem] sm:max-w-[22rem]">{stageText}</span>
        <span class="text-base-content/65 shrink-0 max-sm:hidden">· {stateText}</span>
        <span class="font-mono text-base-content/65 shrink-0">{elapsedText}</span>
      </button>
      <button
        type="button"
        class="btn btn-error btn-outline btn-xs h-5 min-h-0 px-1.5 shrink-0"
        disabled={stopping}
        on:click={stopTask}
      >
        {$t('activity.stop')}
      </button>

      {#if logsOpen}
        <div class="absolute right-0 top-full mt-1 z-50 w-80 sm:w-96 rounded-lg border border-base-content/15 bg-base-100 p-2.5 text-xs space-y-1.5">
          <div class="flex items-center justify-between border-b border-base-content/10 pb-1">
            <span class="font-semibold">{$t('activity.logs')}</span>
            <button type="button" class="btn btn-ghost btn-xs h-5 min-h-0 px-1" on:click={() => logsOpen = false}>{$t('common.close')}</button>
          </div>
          {#if recentLogs.length === 0}
            <p class="text-base-content/65 py-1">{$t('activity.noLogs')}</p>
          {:else}
            <div class="max-h-48 overflow-y-auto space-y-1 font-mono leading-relaxed">
              {#each recentLogs as entry}
                <div class="flex gap-1.5">
                  <span class="text-base-content/40 shrink-0">{entry.time}</span>
                  <span class={entry.level === 'error' ? 'text-error' : entry.level === 'warn' ? 'text-warning' : entry.level === 'success' ? 'text-success' : 'text-base-content/80'}>{entry.msg}</span>
                </div>
              {/each}
            </div>
          {/if}
        </div>
      {/if}
    </div>
  {:else}
    <div class="flex flex-wrap items-center gap-2 rounded-lg border border-base-content/15 bg-base-300/70 px-3 py-2 text-xs" role="status">
      <span class="w-2 h-2 rounded-full shrink-0 {dotClass}"></span>
      <span class="font-medium text-base-content min-w-0 break-words">{stageText}</span>
      <span class="text-base-content/65">· {stateText}</span>
      <span class="font-mono text-base-content/65">· {elapsedText}</span>
      <span class="flex-1"></span>
      <button
        type="button"
        class="btn btn-error btn-outline btn-xs"
        disabled={stopping}
        on:click={stopTask}
      >
        {$t('activity.stop')}
      </button>
    </div>
  {/if}
{/if}
