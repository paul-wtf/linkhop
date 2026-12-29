<script lang="ts">
  import { t } from '#lib/i18n.ts';
  import { byServiceOrder } from '#lib/serviceOrder.ts';
  import { serviceOrder } from '#lib/stores/preferences.ts';
  import { services } from '#lib/stores/services.ts';
  import ServiceIcon from './ServiceIcon.svelte';

  let ids = $derived(Object.keys($services).sort(byServiceOrder($serviceOrder)));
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
