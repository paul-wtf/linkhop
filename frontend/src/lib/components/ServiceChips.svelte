<script lang="ts">
  import type { ConvertResponse } from '#lib/api/types.ts';
  import { toDeepLink } from '#lib/deepLinks.ts';
  import { useDeepLinks } from '#lib/stores/preferences.ts';
  import { services } from '#lib/stores/services.ts';

  interface Props {
    result: ConvertResponse;
  }

  let { result }: Props = $props();

  function linkHref(service: string, url: string): string {
    return $useDeepLinks ? toDeepLink(service, url) : url;
  }
</script>

<div class="chips">
  <a
    class="chip is-source"
    href={linkHref(result.source.service, result.source.url)}
    target="_blank"
    rel="noopener noreferrer"
  >
    {$services[result.source.service]?.name ?? result.source.service}
  </a>
  {#each Object.entries(result.targets) as [sid, target] (sid)}
    {#if (target.status === 'ok' || target.status === 'ok_low') && target.url}
      <a class="chip" href={linkHref(sid, target.url)} target="_blank" rel="noopener noreferrer">
        {$services[sid]?.name ?? sid}{target.status === 'ok_low' ? ' ~' : ''}
      </a>
    {/if}
  {/each}
</div>

<style>
  .chips {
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
    border-radius: var(--r-md);
    background: var(--mantle);
    color: var(--text);
    text-decoration: none;
  }
  .chip:hover {
    background: var(--base);
    text-decoration: underline;
    text-underline-offset: 3px;
  }
  .chip.is-source {
    background: var(--accent-text);
    color: var(--accent-contrast);
    font-weight: 600;
  }
</style>
