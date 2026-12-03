<script>
  import { onDestroy } from 'svelte';
  import { api, apiFetch } from '../lib/api.js';
  import { settings, addToast, taskRunning } from '../lib/stores.js';
  import { t } from '../lib/i18n/index.js';
  import TaskStatus from './TaskStatus.svelte';

  let collapsed = false;
  let images = [];
  let selected = -1;
  let file = null;
  let preview = '';
  let mode = 'both';
  let result = null;
  let name = '';
  let busy = false;
  let savedChar = false;
  let savedScene = false;
  let manualScenery = false;

  function remember() {
    if (selected >= 0) {
      images[selected] = { file, mode, result, name, savedChar, savedScene, manualScenery };
    }
  }

  function add(files) {
    if (busy || !files?.length) return;
    remember();
    const start = images.length;
    images = [
      ...images,
      ...Array.from(files, f => ({
        file: f,
        mode,
        result: null,
        name: '',
        savedChar: false,
        savedScene: false,
        manualScenery: false,
      })),
    ];
    choose(start);
  }

  function choose(i) {
    remember();
    selected = i;
    select(images[i].file);
    ({ mode, result, name, savedChar, savedScene, manualScenery } = images[i]);
  }

  function select(next) {
    if (busy || !next) return;
    if (preview) URL.revokeObjectURL(preview);
    file = next;
    preview = URL.createObjectURL(file);
    result = null;
    name = '';
  }

  onDestroy(() => {
    if (preview) URL.revokeObjectURL(preview);
  });

  async function analyze() {
    if (!file || busy) return;
    busy = true;
    try {
      const data = new FormData();
      data.append('image', file);
      data.append('mode', mode);
      const res = await apiFetch('/api/image-draft', { method: 'POST', body: data });
      const parsed = await res.json();
      if (!res.ok) throw new Error(parsed.error || parsed.message || 'Image analysis failed');
      result = {
        character_name: parsed.character_name || '',
        appearance: parsed.appearance || '',
        location_name: parsed.location_name || '',
        scenery: parsed.scenery || '',
      };
      name = name.trim() || result.character_name || '';
      savedChar = false;
      savedScene = false;
      manualScenery = false;
    } catch (e) {
      addToast(e.message, 'error');
    } finally {
      busy = false;
    }
  }

  async function save(kind) {
    if (!result || busy) return;
    busy = true;
    try {
      if (kind === 'character') {
        await api('POST', '/api/characters', { name: name.trim(), appearance: result.appearance });
        savedChar = true;
      } else if (kind === 'scene') {
        await api('POST', '/api/worldview', {
          name: result.location_name.trim(),
          category: 'geography',
          description: result.scenery,
        });
        savedScene = true;
      } else if (kind === 'both') {
        if (canSaveChar) {
          await api('POST', '/api/characters', { name: name.trim(), appearance: result.appearance });
          savedChar = true;
        }
        if (canSaveScene) {
          await api('POST', '/api/worldview', {
            name: result.location_name.trim(),
            category: 'geography',
            description: result.scenery,
          });
          savedScene = true;
        }
      }
      settings.set(await api('GET', '/api/settings'));
      addToast($t('common.save'), 'success');
    } catch (e) {
      addToast(e.message, 'error');
    } finally {
      busy = false;
    }
  }

  $: hasCharData = !!result && (mode !== 'scene') && !!(name.trim() || result.appearance?.trim());
  $: hasSceneData = !!result && (mode !== 'character') && !!(result.location_name?.trim() || result.scenery?.trim());
  $: canSaveChar = !!result && !savedChar && !!name.trim() && !!result.appearance?.trim();
  $: canSaveScene = !!result && !savedScene && !!result.location_name?.trim() && !!result.scenery?.trim();
</script>

<!-- svelte-ignore a11y-no-static-element-interactions -->
<div class="card bg-base-200" on:dragover|preventDefault on:drop|preventDefault={e => add(e.dataTransfer.files)}>
  <div class="card-body p-4 gap-2.5">
    <!-- svelte-ignore a11y-click-events-have-key-events -->
    <div class="flex justify-between items-center cursor-pointer select-none" on:click={() => collapsed = !collapsed}>
      <h3 class="card-title text-base">{$t('wf.image')}</h3>
      <svg class="w-4 h-4 text-base-content/65 transition-transform" class:rotate-180={collapsed} viewBox="0 0 20 20" fill="currentColor">
        <path fill-rule="evenodd" d="M5.23 7.21a.75.75 0 011.06.02L10 11.168l3.71-3.938a.75.75 0 111.08 1.04l-4.25 4.5a.75.75 0 01-1.08 0l-4.25-4.5a.75.75 0 01.02-1.06z" clip-rule="evenodd" />
      </svg>
    </div>

    {#if !collapsed}
      <div class="grid gap-3 md:grid-cols-[minmax(0,1fr)_minmax(0,1.25fr)] items-start">
        <div class="space-y-2.5 min-w-0">
          <input
            type="file"
            multiple
            class="file-input file-input-sm w-full"
            accept="image/png,image/jpeg,image/webp"
            disabled={busy}
            on:change={e => add(e.currentTarget.files)}
          />
          {#if images.length > 1}
            <div class="flex flex-wrap gap-1">
              {#each images as img, i}
                <button
                  type="button"
                  class="btn btn-xs"
                  class:btn-primary={i === selected}
                  class:btn-ghost={i !== selected}
                  disabled={busy}
                  on:click={() => choose(i)}
                >
                  {img.file.name}
                </button>
              {/each}
            </div>
          {/if}
          {#if preview}
            <img class="max-h-60 w-full rounded-lg bg-base-300 object-contain p-1" src={preview} alt={$t('wf.image')} />
          {/if}
          <div class="flex flex-wrap items-center justify-between gap-2">
            <div class="flex items-center gap-1.5">
              <span class="text-xs text-base-content/65">{$t('wf.imageMode.label')}</span>
              <div class="join">
                {#each [['both', 'wf.imageMode.both'], ['character', 'wf.imageMode.character'], ['scene', 'wf.imageMode.scene']] as [id, labelKey]}
                  <button
                    type="button"
                    class="btn btn-xs join-item"
                    class:btn-primary={mode === id}
                    class:btn-outline={mode !== id}
                    disabled={busy}
                    on:click={() => mode = id}
                  >
                    {$t(labelKey)}
                  </button>
                {/each}
              </div>
            </div>
            <button
              type="button"
              class="btn btn-primary btn-xs"
              disabled={!file || busy || $taskRunning}
              on:click={analyze}
            >
              {$t('wf.analyze')}
            </button>
          </div>
          {#if busy && $taskRunning}
            <TaskStatus compact={false} />
          {/if}
        </div>

        {#if result}
          <div class="space-y-2.5 min-w-0">
            {#if mode !== 'scene'}
              <div class="bg-base-300 rounded-lg p-3 space-y-2">
                <div class="flex items-center justify-between gap-2">
                  <span class="text-xs font-semibold text-base-content/80">{$t('wf.imageMode.character')}</span>
                  {#if savedChar}<span class="badge badge-success badge-xs">{$t('wf.savedBadge')}</span>{/if}
                </div>
                <div>
                  <span class="text-xs text-base-content/65 mb-0.5 block">{$t('wf.suggestedName')}</span>
                  <input class="input input-sm w-full" bind:value={name} placeholder={$t('wf.suggestedName')} />
                </div>
                <div>
                  <span class="text-xs text-base-content/65 mb-0.5 block">{$t('facts.field.appearance')}</span>
                  <textarea class="textarea textarea-sm w-full text-sm" rows="3" bind:value={result.appearance}></textarea>
                </div>
                <div class="flex items-center gap-1.5">
                  <button
                    type="button"
                    class="btn btn-success btn-xs"
                    disabled={busy || !canSaveChar || $taskRunning}
                    on:click={() => save('character')}
                  >
                    {$t('wf.saveCharacter')}
                  </button>
                </div>
              </div>
            {/if}

            {#if mode !== 'character'}
              {#if mode === 'both' && !hasSceneData && !manualScenery}
                <div class="bg-base-300 rounded-lg px-3 py-2 flex items-center justify-between gap-2 text-xs">
                  <span class="text-base-content/65">{$t('wf.noScenery')}</span>
                  <button type="button" class="btn btn-ghost btn-xs" on:click={() => manualScenery = true}>{$t('wf.addSceneryManually')}</button>
                </div>
              {:else}
                <div class="bg-base-300 rounded-lg p-3 space-y-2">
                  <div class="flex items-center justify-between gap-2">
                    <span class="text-xs font-semibold text-base-content/80">{$t('wf.scenes')}</span>
                    {#if savedScene}<span class="badge badge-success badge-xs">{$t('wf.savedBadge')}</span>{/if}
                  </div>
                  <div>
                    <span class="text-xs text-base-content/65 mb-0.5 block">{$t('wf.scenes')}</span>
                    <input class="input input-sm w-full" bind:value={result.location_name} />
                  </div>
                  <div>
                    <span class="text-xs text-base-content/65 mb-0.5 block">{$t('config.wv.description')}</span>
                    <textarea class="textarea textarea-sm w-full text-sm" rows="3" bind:value={result.scenery}></textarea>
                  </div>
                  <div class="flex items-center gap-1.5">
                    <button
                      type="button"
                      class="btn btn-success btn-xs"
                      disabled={busy || !canSaveScene || $taskRunning}
                      on:click={() => save('scene')}
                    >
                      {$t('wf.saveScene')}
                    </button>
                  </div>
                </div>
              {/if}
            {/if}

            {#if mode === 'both' && canSaveChar && canSaveScene}
              <div class="flex justify-end">
                <button
                  type="button"
                  class="btn btn-primary btn-xs"
                  disabled={busy || $taskRunning}
                  on:click={() => save('both')}
                >
                  {$t('wf.saveBoth')}
                </button>
              </div>
            {/if}
          </div>
        {/if}
      </div>
    {/if}
  </div>
</div>
