<script lang="ts">
  import type { TargetResult } from '#lib/api/types.ts';
  import { toDeepLink } from '#lib/deepLinks.ts';
  import { t } from '#lib/i18n.ts';
  import { useDeepLinks } from '#lib/stores/preferences.ts';
  import CopyButton from './CopyButton.svelte';
  import ServiceIcon from './ServiceIcon.svelte';

  interface Props {
    serviceId: string;
    displayName: string;
    result: TargetResult | null;
    index?: number;
    isSource?: boolean;
    isPreferred?: boolean;
  }

  let {
    serviceId,
    displayName,
    result,
    isSource = false,
    isPreferred = false,
    index = 0
  }: Props = $props();

  let pickedUrl: string | null = $state(null);
  let menuOpen = $state(false);
  let toggle: HTMLButtonElement | undefined = $state();

  // The URL, not the object: a stream repeats the same answer as a new object, which must keep a pick.
  let matchUrl = $derived(result?.url);

  $effect(() => {
    void matchUrl;
    pickedUrl = null;
    menuOpen = false;
  });

  function closeMenu() {
    menuOpen = false;
    toggle?.focus();
  }

  function pick(url: string | null | undefined) {
    pickedUrl = url ?? null;
    closeMenu();
  }

  function onMenuKey(event: KeyboardEvent) {
    if (menuOpen && event.key === 'Escape') closeMenu();
  }

  let candidates = $derived.by(() => {
    if (!result) return [];
    const alts = result.alternatives ?? [];
    return [result, ...alts];
  });

  let activeResult = $derived(
    (pickedUrl && candidates.find(({ url }) => url === pickedUrl)) || result
  );

  let matched = $derived(
    activeResult?.status !== 'ok_low'
      ? null
      : activeResult.title
        ? [activeResult.title, activeResult.artists?.join(', ')].filter(Boolean).join(' · ')
        : $t('match_inexact')
  );
  let linkUrl = $derived(
    activeResult?.status === 'ok' || activeResult?.status === 'ok_low'
      ? (activeResult.url ?? null)
      : null
  );
  let hrefUrl = $derived(linkUrl ? ($useDeepLinks ? toDeepLink(serviceId, linkUrl) : linkUrl) : null);
  let alternativeCount = $derived(result?.alternatives?.length ?? 0);
</script>

{#snippet service()}
  <ServiceIcon id={serviceId} />
  <span class="text">
    <span class="line">
      <span class="service-name">{displayName}</span>
      {#if isSource}
        <span class="note">{$t('badge_source')}</span>
      {/if}
      {#if isPreferred}
        <span class="note">{$t('badge_mine')}</span>
      {/if}
    </span>
    {#if matched}
      <span class="matched" title={$t('match_inexact')}>{matched}</span>
    {/if}
  </span>
{/snippet}

<div
  class="row"
  data-service-id={serviceId}
  aria-busy={result ? undefined : 'true'}
  style:--i={index}
>
  {#if hrefUrl}
    <a class="service link" href={hrefUrl} target="_blank" rel="noopener noreferrer">
      {@render service()}
    </a>
  {:else}
    <div class="service">
      {@render service()}
    </div>
  {/if}

  {#if !result}
    <span class="waiting" aria-hidden="true"></span>
  {/if}

  {#if alternativeCount > 0}
    <button
      type="button"
      class={['more', { inexact: matched }]}
      bind:this={toggle}
      aria-expanded={menuOpen}
      onclick={() => (menuOpen = !menuOpen)}
      onkeydown={onMenuKey}
    >
      {$t('more_matches', { n: alternativeCount })}
    </button>
  {/if}

  {#if menuOpen}
    <div class="alt-menu" role="menu" aria-label={$t('other_matches')}>
      {#each candidates as cand, ci (cand.url ?? ci)}
        <button
          type="button"
          role="menuitemradio"
          aria-checked={cand === activeResult}
          class={{ selected: cand === activeResult }}
          onclick={() => pick(cand.url)}
          onkeydown={onMenuKey}
        >
          <span class="alt-title">
            {[cand.title, cand.artists?.join(', ')].filter(Boolean).join(' · ') || cand.url}
          </span>
          {#if cand.confidence != null}
            <span class="alt-score">{Math.round(cand.confidence * 100)}%</span>
          {/if}
        </button>
      {/each}
    </div>
  {/if}

  {#if linkUrl}
    <CopyButton value={linkUrl} label={$t('copy_service_link', { name: displayName })} />
  {/if}
</div>

<style>
  /* Each row drops in a moment after the one above it, also when all
     results arrive at once from the cache. */
  .row {
    display: grid;
    grid-template-columns: minmax(0, 1fr) auto auto;
    align-items: center;
    /* Brings the copy glyph out to the column's edge. */
    margin-right: -10px;
    animation: row-in var(--dur) var(--ease-spring) backwards;
    animation-delay: calc(var(--i) * 45ms);
  }
  @keyframes row-in {
    from { opacity: 0; transform: translateY(-6px); }
    to   { opacity: 1; transform: translateY(0); }
  }
  .service {
    display: flex;
    align-items: center;
    gap: 12px;
    min-width: 0;
    min-height: 48px;
    color: var(--text);
    text-decoration: none;
  }
  .link:hover .service-name {
    color: var(--accent-text);
    text-decoration: underline;
    text-underline-offset: 3px;
  }
  .text {
    display: flex;
    flex-direction: column;
    min-width: 0;
    line-height: 1.4;
  }
  .line {
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    column-gap: 8px;
  }
  .service-name {
    font-weight: 700;
    transition: color var(--dur-fast) var(--ease-out);
  }
  .note {
    color: var(--text-muted);
    font-size: 0.84rem;
  }
  .matched {
    color: var(--warning);
    font-size: 0.84rem;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .waiting {
    width: 5rem;
    height: 0.8rem;
    margin-right: 10px;
    border-radius: var(--r-xs);
    --glint: color-mix(in srgb, var(--surface0), var(--text) 14%);
    background: linear-gradient(100deg, var(--surface0) 40%, var(--glint) 50%, var(--surface0) 60%);
    background-size: 200% 100%;
    animation: waiting 1.4s linear infinite;
  }
  @keyframes waiting {
    from { background-position: 100% 0; }
    to   { background-position: -100% 0; }
  }
  .more {
    min-width: 44px;
    min-height: 44px;
    padding: 0 8px;
    border: 0;
    border-radius: var(--r-xs);
    background: transparent;
    color: var(--text-muted);
    font: inherit;
    font-size: 0.84rem;
    text-decoration: underline;
    text-underline-offset: 3px;
    white-space: nowrap;
    cursor: pointer;
  }
  .inexact {
    color: var(--warning);
  }
  .alt-menu {
    display: flex;
    flex-direction: column;
    gap: 4px;
    /* The copy button follows in the markup, for the tab order, and belongs in the row above. */
    grid-area: 2 / 1 / auto / -1;
    min-width: 0;
    margin: 4px 10px 8px 0;
    padding: 6px;
    border-radius: var(--r-md);
    background: var(--surface0);
  }
  .alt-menu button {
    display: flex;
    justify-content: space-between;
    align-items: center;
    gap: 8px;
    min-height: 44px;
    padding: 0 10px;
    border: 0;
    border-radius: var(--r-xs);
    background: transparent;
    color: var(--text-muted);
    font: inherit;
    font-size: 0.84rem;
    text-align: left;
    cursor: pointer;
  }
  .alt-menu button:hover,
  .alt-menu button.selected {
    background: var(--surface1);
    color: var(--text);
  }
  .alt-title {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .alt-score {
    flex-shrink: 0;
  }
</style>
