<script lang="ts">
  import { onDestroy } from 'svelte';
  import type { ConvertResponse } from '#lib/api/types.ts';
  import { formatLinksText } from '#lib/deepLinks.ts';
  import { t } from '#lib/i18n.ts';
  import { planRows } from '#lib/resultRows.ts';
  import { createCopyFeedback } from '#lib/stores/copyFeedback.ts';
  import { hiddenServices, preferredService, serviceOrder } from '#lib/stores/preferences.ts';
  import { services } from '#lib/stores/services.ts';
  import ServiceRow from './ServiceRow.svelte';

  interface Props {
    result: ConvertResponse;
    pending?: string[];
  }

  let { result, pending = [] }: Props = $props();

  function displayName(id: string): string {
    return $services[id]?.name ?? id;
  }

  let plan = $derived(
    planRows({
      sourceService: result.source.service,
      sourceUrl: result.source.url,
      targets: result.targets ?? {},
      pending,
      preferred: $preferredService,
      hidden: $hiddenServices,
      order: $serviceOrder
    })
  );

  let fold = $derived(
    [
      plan.notFound.length
        ? $t('fold_not_on', { names: plan.notFound.map(displayName).join(', ') })
        : null,
      plan.failed.length
        ? $t('fold_failed', { names: plan.failed.map(({ id }) => displayName(id)).join(', ') })
        : null
    ]
      .filter(Boolean)
      .join(' · ')
  );
  let failures = $derived(
    plan.failed
      .filter(({ message }) => message)
      .map(({ id, message }) => `${displayName(id)}: ${message}`)
      .join('\n')
  );

  let identifiers = $derived(
    (['isrc', 'upc'] as const).flatMap((kind) => {
      const value = result.source[kind];
      return value ? [{ kind, value }] : [];
    })
  );

  const idFeedback = { isrc: createCopyFeedback(), upc: createCopyFeedback() };
  const { copied: isrcCopied, copyFailed: isrcFailed } = idFeedback.isrc;
  const { copied: upcCopied, copyFailed: upcFailed } = idFeedback.upc;
  let idStatus = $derived({
    isrc: $isrcFailed ? $t('failed') : $isrcCopied ? $t('copied') : '',
    upc: $upcFailed ? $t('failed') : $upcCopied ? $t('copied') : ''
  });

  const allFeedback = createCopyFeedback();
  const { copied: allCopied, copyFailed: allFailed } = allFeedback;

  onDestroy(() => {
    idFeedback.isrc.destroy();
    idFeedback.upc.destroy();
    allFeedback.destroy();
  });
</script>

<div class="services">
  <div class="list" style:--rows={Math.ceil((plan.rows.length + (fold ? 1 : 0)) / 2)}>
    {#each plan.rows as row, index (row.id)}
      <ServiceRow
        serviceId={row.id}
        displayName={displayName(row.id)}
        result={row.result}
        isSource={row.isSource}
        isPreferred={row.id === $preferredService}
        {index}
      />
    {/each}
    {#if fold}
      <p class="fold" title={failures || undefined}>{fold}</p>
    {/if}
  </div>
</div>

<div class="footer">
  <button
    type="button"
    class="copy-all"
    onclick={() => allFeedback.copy(formatLinksText(result, displayName))}
  >
    {$allFailed ? $t('failed') : $allCopied ? $t('copied') : $t('copy_formatted')}
  </button>
  {#if identifiers.length}
    <div class="identifiers">
      {#each identifiers as { kind, value } (kind)}
        <button
          type="button"
          class="identifier"
          title={$t(`copy_${kind}`)}
          onclick={() => idFeedback[kind].copy(value)}
        >
          {kind.toUpperCase()}
          {value}{idStatus[kind] ? ` · ${idStatus[kind]}` : ''}
        </button>
      {/each}
    </div>
  {/if}
</div>

<style>
  .services {
    container-type: inline-size;
  }
  .list {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    /* A row stretched to a taller neighbour would centre its content lower. */
    align-items: start;
  }
  /* A fixed split instead of CSS columns, which rebalance and move rows when a menu opens. */
  @container (min-width: 680px) {
    .list {
      grid-auto-flow: column;
      grid-template-columns: repeat(2, minmax(0, 1fr));
      grid-template-rows: repeat(var(--rows), auto);
      column-gap: 40px;
    }
  }
  .fold {
    margin: 0;
    padding-top: 14px;
    color: var(--text-muted);
    font-size: 0.84rem;
  }
  .footer {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    column-gap: 16px;
    margin-top: 12px;
  }
  .identifiers {
    display: flex;
    flex-wrap: wrap;
    justify-content: flex-end;
    column-gap: 20px;
    margin-left: auto;
  }
  button {
    min-width: 44px;
    min-height: 44px;
    padding: 0;
    border: 0;
    border-radius: var(--r-xs);
    background: transparent;
    font: inherit;
    cursor: pointer;
    transition: color var(--dur-fast) var(--ease-out);
  }
  button:hover {
    color: var(--accent-text);
    text-decoration: underline;
    text-underline-offset: 3px;
  }
  .copy-all {
    color: var(--text);
    font-size: 0.9rem;
    text-decoration: underline;
    text-underline-offset: 3px;
  }
  .copy-all:hover {
    text-decoration-thickness: 2px;
  }
  .identifier {
    color: var(--text-muted);
    font-size: 0.8rem;
  }
</style>
