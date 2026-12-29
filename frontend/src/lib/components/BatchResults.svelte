<script lang="ts">
  import { t } from '#lib/i18n.ts';
  import type { BatchConvertResponse } from '#lib/api/types.ts';
  import ServiceChips from './ServiceChips.svelte';

  interface Props {
    batch: BatchConvertResponse;
  }

  let { batch }: Props = $props();
</script>

<section class="batch" aria-label={$t('batch_title', { n: batch.items.length })}>
  <header class="batch-head">
    <h2>{$t('batch_title', { n: batch.items.length })}</h2>
    {#if batch.truncated}
      <p class="note">{$t('batch_truncated')}</p>
    {/if}
  </header>

  <ul class="items">
    {#each batch.items as item (item.url)}
      <li class="row">
        {#if item.status === 'ok' && item.result}
          <div class="meta">
            {#if item.result.source.artwork}
              <img class="thumb" src={item.result.source.artwork} alt="" loading="lazy" />
            {/if}
            <div class="text">
              <div class="title">{item.result.source.title}</div>
              <div class="artist">{item.result.source.artists.join(', ')}</div>
            </div>
          </div>
          <ServiceChips result={item.result} />
        {:else}
          <div class="err-row">
            <span class="err-url">{item.url}</span>
            <span class="err-msg">{item.error?.message ?? $t('error')}</span>
          </div>
        {/if}
      </li>
    {/each}
  </ul>
</section>

<style>
  .batch {
    display: flex;
    flex-direction: column;
    gap: 0.75rem;
  }
  .batch-head {
    display: flex;
    justify-content: space-between;
    align-items: baseline;
    gap: 0.75rem;
  }
  .batch-head h2 {
    margin: 0;
    font-size: 0.95rem;
    color: var(--text-muted);
    font-weight: 600;
  }
  .note {
    margin: 0;
    font-size: 0.8rem;
    color: var(--text-dim);
  }
  .items {
    list-style: none;
    margin: 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: 0.6rem;
  }
  .row {
    min-height: 44px;
    background: var(--surface0);
    border-radius: var(--r-md);
    padding: 0.85rem 1rem;
    display: flex;
    flex-direction: column;
    gap: 0.65rem;
  }
  .meta {
    display: flex;
    align-items: center;
    gap: 0.75rem;
    min-width: 0;
  }
  .thumb {
    width: 40px;
    height: 40px;
    border-radius: 6px;
    object-fit: cover;
    flex-shrink: 0;
  }
  .text {
    min-width: 0;
  }
  .title {
    font-weight: 700;
    font-size: 0.95rem;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .artist {
    font-size: 0.82rem;
    color: var(--text-soft);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .err-row {
    display: flex;
    flex-direction: column;
    gap: 0.2rem;
    font-size: 0.85rem;
  }
  .err-url {
    color: var(--text);
    word-break: break-all;
  }
  .err-msg {
    color: var(--error);
    font-size: 0.8rem;
  }
</style>
