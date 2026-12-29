<script lang="ts">
  import { t } from '#lib/i18n.ts';
  import { services } from '#lib/stores/services.ts';
  import { useDeepLinks } from '#lib/stores/preferences.ts';
  import { toDeepLink } from '#lib/deepLinks.ts';
  import type { BatchConvertResponse } from '#lib/api/types.ts';

  interface Props {
    batch: BatchConvertResponse;
  }

  let { batch }: Props = $props();

  function linkHref(service: string, url: string): string {
    return $useDeepLinks ? toDeepLink(service, url) : url;
  }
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
      <li class="row" class:is-error={item.status === 'error'}>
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
          <div class="links">
            <a
              class="chip is-source"
              href={linkHref(item.result.source.service, item.result.source.url)}
              target="_blank"
              rel="noopener noreferrer"
            >
              {$services[item.result.source.service]?.name ?? item.result.source.service}
            </a>
            {#each Object.entries(item.result.targets) as [sid, target] (sid)}
              {#if (target.status === 'ok' || target.status === 'ok_low') && target.url}
                <a
                  class="chip"
                  href={linkHref(sid, target.url)}
                  target="_blank"
                  rel="noopener noreferrer"
                >
                  {$services[sid]?.name ?? sid}{target.status === 'ok_low' ? ' ~' : ''}
                </a>
              {/if}
            {/each}
          </div>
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
  .links {
    display: flex;
    flex-wrap: wrap;
    gap: 0.4rem;
  }
  .chip {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    min-width: 44px;
    min-height: 44px;
    font-size: 0.78rem;
    padding: 0 0.75rem;
    border-radius: 999px;
    background: var(--mantle);
    color: var(--text);
    text-decoration: none;
  }
  .chip:hover {
    background: var(--base);
  }
  .chip.is-source {
    background: var(--accent-text);
    color: var(--accent-contrast);
    font-weight: 600;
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
