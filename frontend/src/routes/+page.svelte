<script lang="ts">
  import { tick, untrack } from 'svelte';
  import { afterNavigate } from '$app/navigation';
  import { page, type ReadonlyURLSearchParams } from '$app/state';
  import InputBar from '#lib/components/InputBar.svelte';
  import HistoryDropdown from '#lib/components/HistoryDropdown.svelte';
  import ResultHero from '#lib/components/ResultHero.svelte';
  import ResultServices from '#lib/components/ResultServices.svelte';
  import BatchResults from '#lib/components/BatchResults.svelte';
  import PlaylistView from '#lib/components/PlaylistView.svelte';
  import Skeleton from '#lib/components/Skeleton.svelte';
  import ErrorPanel from '#lib/components/ErrorPanel.svelte';
  import SearchResults from '#lib/components/SearchResults.svelte';
  import ShareButton from '#lib/components/ShareButton.svelte';
  import Scene from '#lib/components/Scene.svelte';
  import StartHeadline from '#lib/components/StartHeadline.svelte';
  import ServiceStrip from '#lib/components/ServiceStrip.svelte';
  import RecentCovers from '#lib/components/RecentCovers.svelte';
  import { t } from '#lib/i18n.ts';
  import { convertBatch, convertPlaylistStream, convertStream, search } from '#lib/api/client.ts';
  import { ApiError } from '#lib/api/types.ts';
  import { addHistory } from '#lib/stores/history.ts';
  import { extractLinks, isLink, isPlaylistUrl } from '#lib/link.ts';
  import { withViewTransition } from '#lib/viewTransition.ts';
  import type {
    BatchConvertResponse,
    ConvertResponse,
    PlaylistMeta,
    PlaylistTrackResult,
    SearchResult
  } from '#lib/api/types.ts';

  let inputValue = $state('');
  let dropdownOpen = $state(false);
  let loading = $state(false);
  let result: ConvertResponse | null = $state(null);
  let batchResult: BatchConvertResponse | null = $state(null);
  let playlistMeta: PlaylistMeta | null = $state(null);
  let playlistTracks: PlaylistTrackResult[] = $state([]);
  let playlistExpected = $state(0);
  let playlistStreaming = $state(false);
  let error: ApiError | null = $state(null);
  let matches: SearchResult[] | null = $state(null);
  let pending: string[] = $state([]);
  let complete = $state(false);
  let currentController: AbortController | null = null;

  type View = 'loading' | 'error' | 'playlist' | 'batch' | 'search' | 'result' | 'start';

  let view = $derived.by((): View => {
    if (loading && !result && !playlistMeta) return 'loading';
    if (error) return 'error';
    if (playlistMeta) return 'playlist';
    if (batchResult) return 'batch';
    if (matches) return 'search';
    if (result) return 'result';
    return 'start';
  });

  let variant = $derived<'start' | 'result' | 'plain'>(
    view === 'result' || view === 'loading' ? 'result' : view === 'start' ? 'start' : 'plain'
  );

  let setupHint = $derived($t('start_setup_hint', { setup: '|' }).split('|'));

  function resetViews() {
    error = null;
    result = null;
    batchResult = null;
    playlistMeta = null;
    playlistTracks = [];
    playlistExpected = 0;
    playlistStreaming = false;
    matches = null;
    pending = [];
    complete = false;
  }

  async function runConvert(url: string) {
    currentController?.abort();
    const ctrl = new AbortController();
    currentController = ctrl;
    loading = true;
    resetViews();
    inputValue = url;
    try {
      const res = await convertStream(url, {
        signal: ctrl.signal,
        onSource: (source, waiting) => {
          if (ctrl.signal.aborted) return;
          pending = waiting;
          result = { source, targets: {}, cache: { hit: false, ttl_seconds: 0 } };
        },
        onTarget: (service, target) => {
          if (ctrl.signal.aborted || !result) return;
          result = { ...result, targets: { ...result.targets, [service]: target } };
        }
      });
      if (ctrl.signal.aborted) return;
      result = res;
      complete = true;
      addHistory({
        sourceUrl: url,
        title: res.source.title,
        artists: res.source.artists,
        coverUrl: res.source.artwork || null,
        timestamp: Date.now()
      });
    } catch (e) {
      if (ctrl.signal.aborted || (e as DOMException).name === 'AbortError') return;
      error = e instanceof ApiError ? e : new ApiError('server_error', 0, String(e), url);
    } finally {
      if (currentController === ctrl) {
        loading = false;
        currentController = null;
      }
    }
  }

  async function runBatch(text: string) {
    currentController?.abort();
    const ctrl = new AbortController();
    currentController = ctrl;
    loading = true;
    resetViews();
    inputValue = text;
    try {
      const res = await convertBatch({ text }, { signal: ctrl.signal });
      if (ctrl.signal.aborted) return;
      batchResult = res;
    } catch (e) {
      if (ctrl.signal.aborted || (e as DOMException).name === 'AbortError') return;
      error = e instanceof ApiError ? e : new ApiError('server_error', 0, String(e));
    } finally {
      if (currentController === ctrl) {
        loading = false;
        currentController = null;
      }
    }
  }

  async function runPlaylist(url: string) {
    currentController?.abort();
    const ctrl = new AbortController();
    currentController = ctrl;
    loading = true;
    resetViews();
    playlistStreaming = true;
    inputValue = url;
    try {
      const res = await convertPlaylistStream(url, {
        signal: ctrl.signal,
        onMeta: (meta) => {
          if (ctrl.signal.aborted) return;
          playlistMeta = meta;
          playlistExpected = Math.min(meta.total_tracks, meta.limit);
        },
        onTrack: (_idx, total, item) => {
          if (ctrl.signal.aborted) return;
          playlistExpected = total;
          playlistTracks = [...playlistTracks, item].sort((a, b) => a.index - b.index);
        }
      });
      if (ctrl.signal.aborted) return;
      playlistMeta = res.playlist;
      playlistTracks = res.tracks;
    } catch (e) {
      if (ctrl.signal.aborted || (e as DOMException).name === 'AbortError') return;
      error = e instanceof ApiError ? e : new ApiError('server_error', 0, String(e), url);
    } finally {
      if (currentController === ctrl) {
        loading = false;
        playlistStreaming = false;
        currentController = null;
      }
    }
  }

  async function runSearch(query: string) {
    currentController?.abort();
    const ctrl = new AbortController();
    currentController = ctrl;
    loading = true;
    resetViews();
    inputValue = query;
    try {
      const res = await search(query, { signal: ctrl.signal });
      if (ctrl.signal.aborted) return;
      matches = res.results;
    } catch (e) {
      if (ctrl.signal.aborted || (e as DOMException).name === 'AbortError') return;
      error = e instanceof ApiError ? e : new ApiError('server_error', 0, String(e));
    } finally {
      if (currentController === ctrl) {
        loading = false;
        currentController = null;
      }
    }
  }

  function handleSubmit(raw: string) {
    const trimmed = raw.trim();
    if (!trimmed) return;
    if (isPlaylistUrl(trimmed)) {
      runPlaylist(trimmed);
    } else if (extractLinks(trimmed).length >= 2) {
      runBatch(trimmed);
    } else if (isLink(trimmed)) {
      runConvert(trimmed);
    } else {
      runSearch(trimmed);
    }
  }

  function pick(detail: { url: string; thumb?: HTMLElement }) {
    if (detail.thumb) detail.thumb.style.viewTransitionName = 'cover';
    withViewTransition(async () => {
      dropdownOpen = false;
      runConvert(detail.url);
      await tick();
      scrollTo(0, 0);
    });
  }

  function onWrapFocusOut(event: FocusEvent) {
    const next = event.relatedTarget as Node | null;
    const wrap = event.currentTarget as HTMLElement;
    if (!next || !wrap.contains(next)) {
      dropdownOpen = false;
    }
  }

  function requested(params: ReadonlyURLSearchParams): string | undefined {
    return (
      params.get('url') ||
      params.get('text')?.match(/https?:\/\/\S+/)?.[0] ||
      params.get('q')?.trim()
    );
  }

  $effect(() => {
    const request = requested(page.url.searchParams);
    if (request) untrack(() => handleSubmit(request));
  });

  // Not in the effect: the logo on `/` navigates to the address the page already has.
  afterNavigate(() => {
    if (requested(page.url.searchParams)) return;
    currentController?.abort();
    currentController = null;
    loading = false;
    resetViews();
    inputValue = '';
  });
</script>

<Scene {variant}>
  {#snippet sky()}
    {#if view === 'start'}
      <StartHeadline />
    {/if}
    <div class="input-wrap" onfocusout={onWrapFocusOut}>
      <InputBar
        bind:value={inputValue}
        disabled={loading}
        onsubmit={(detail) => handleSubmit(detail.url)}
        onfocus={() => (dropdownOpen = true)}
      />
      <HistoryDropdown
        open={dropdownOpen}
        onselect={pick}
        onclose={() => (dropdownOpen = false)}
      />
    </div>
    {#if view === 'start'}
      <div class="strip-slot">
        <ServiceStrip />
      </div>
    {:else if view === 'loading'}
      <Skeleton part="sky" />
    {:else if view === 'result' && result}
      <ResultHero {result}>
        {#snippet share(res)}
          {#if complete}
            <ShareButton sourceUrl={res.source.url} title={res.source.title} />
          {/if}
        {/snippet}
      </ResultHero>
    {/if}
  {/snippet}

  {#snippet ground()}
    {#if view === 'start'}
      <RecentCovers onselect={pick} />
      <p class="setup-hint">{setupHint[0]}<a href="/setup">{$t('setup')}</a>{setupHint[1]}</p>
    {:else if view === 'loading'}
      <Skeleton part="ground" />
    {:else if view === 'error' && error}
      {#key error}
        <ErrorPanel {error} />
      {/key}
    {:else if view === 'playlist' && playlistMeta}
      <PlaylistView
        meta={playlistMeta}
        tracks={playlistTracks}
        streaming={playlistStreaming}
        totalExpected={playlistExpected}
      />
    {:else if view === 'batch' && batchResult}
      <BatchResults batch={batchResult} />
    {:else if view === 'search' && matches}
      <SearchResults results={matches} onselect={pick} />
    {:else if view === 'result' && result}
      <ResultServices {result} {pending} />
    {/if}
  {/snippet}
</Scene>

<style>
  .input-wrap {
    position: relative;
  }
  /* Holds the strip's place until /services answers: 14 px gap and 20 px icons. */
  .strip-slot {
    display: flow-root;
    min-height: 34px;
  }
  .setup-hint {
    margin: 36px 0 0;
    color: var(--text-muted);
    font-size: 0.86rem;
    line-height: 1.5;
  }
  .setup-hint a {
    color: var(--text);
    text-underline-offset: 0.2em;
  }

  @media (min-width: 860px) {
    .setup-hint { margin-top: 24px; }
  }
</style>
