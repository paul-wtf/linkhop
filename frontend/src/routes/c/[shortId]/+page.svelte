<script lang="ts">
  import { onMount } from 'svelte';
  import { page } from '$app/state';
  import ResultHero from '#lib/components/ResultHero.svelte';
  import ResultServices from '#lib/components/ResultServices.svelte';
  import Skeleton from '#lib/components/Skeleton.svelte';
  import ErrorPanel from '#lib/components/ErrorPanel.svelte';
  import AutoOpen from '#lib/components/AutoOpen.svelte';
  import Scene from '#lib/components/Scene.svelte';
  import { t } from '#lib/i18n.ts';
  import { preferredLink } from '#lib/preferred.ts';
  import { autoOpen, preferredService } from '#lib/stores/preferences.ts';
  import { services } from '#lib/stores/services.ts';
  import { lookup } from '#lib/api/client.ts';
  import { ApiError } from '#lib/api/types.ts';
  import type { ConvertResponse } from '#lib/api/types.ts';

  let loading = $state(true);
  let result: ConvertResponse | null = $state(null);
  let error: ApiError | null = $state(null);
  let openUrl = $derived(result && $autoOpen ? preferredLink(result, $preferredService) : null);

  onMount(async () => {
    // Route matcher /c/[shortId] guarantees a non-empty string here.
    const shortId = page.params.shortId!;
    try {
      result = await lookup(shortId);
    } catch (e) {
      error = e instanceof ApiError ? e : new ApiError('server_error', 0, String(e));
    } finally {
      loading = false;
    }
  });
</script>

<Scene variant={error ? 'plain' : 'result'}>
  {#snippet sky()}
    {#if loading}
      <Skeleton part="sky" />
    {:else if result}
      {#if openUrl && $preferredService}
        <AutoOpen url={openUrl} serviceName={$services[$preferredService]?.name ?? $preferredService} />
      {/if}
      <ResultHero {result} />
    {/if}
  {/snippet}

  {#snippet ground()}
    {#if loading}
      <Skeleton part="ground" />
    {:else if error}
      {#key error}
        <ErrorPanel {error} />
      {/key}
    {:else if result}
      <ResultServices {result} />
      {#if result.opens}
        <p class="opens">{$t(result.opens === 1 ? 'opens_one' : 'opens_other', { n: result.opens })}</p>
      {/if}
    {/if}
  {/snippet}
</Scene>

<style>
  .opens {
    margin: 8px 0 0;
    color: var(--text-muted);
    font-size: 0.82rem;
    text-align: right;
  }
</style>
