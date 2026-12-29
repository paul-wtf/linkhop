<script lang="ts">
  import { t } from '#lib/i18n.ts';
  import { serviceOrder } from '#lib/stores/preferences.ts';
  import { services } from '#lib/stores/services.ts';
  import ServiceIcon from './ServiceIcon.svelte';

  function rank(id: string): number {
    const at = $serviceOrder.indexOf(id);
    return at < 0 ? $serviceOrder.length : at;
  }

  let ids = $derived(Object.keys($services).sort((a, b) => rank(a) - rank(b)));
  let names = $derived(ids.map((id) => $services[id].name).join(', '));
</script>

{#if ids.length}
  <div class="strip" role="img" aria-label={$t('works_with', { names })}>
    {#each ids as id (id)}
      <ServiceIcon {id} />
    {/each}
  </div>
{/if}

<style>
  .strip {
    display: flex;
    flex-wrap: wrap;
    gap: 16px;
    /* Into the gutter: eight icons are 4 px wider than the column on a 320 px phone. */
    margin: 14px calc(-1 * var(--gutter)) 0 0;
  }
</style>
