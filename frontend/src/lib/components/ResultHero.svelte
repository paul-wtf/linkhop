<script lang="ts">
  import type { ConvertResponse } from '#lib/api/types.ts';
  import { accentFor, hslCss, loadCoverHue, type Hue } from '#lib/coverColor.ts';
  import { toDeepLink } from '#lib/deepLinks.ts';
  import { t } from '#lib/i18n.ts';
  import { preferredLink } from '#lib/preferred.ts';
  import { preferredService, useDeepLinks } from '#lib/stores/preferences.ts';
  import { services } from '#lib/stores/services.ts';
  import { effectiveTheme } from '#lib/stores/theme.ts';
  import CopyButton from './CopyButton.svelte';
  import Record from './Record.svelte';

  interface Props {
    result: ConvertResponse;
    share?: import('svelte').Snippet<[ConvertResponse]>;
  }

  let { result, share }: Props = $props();

  let hue: Hue | null = $state(null);
  let tint = $derived(hue ? hslCss(accentFor(hue, $effectiveTheme)) : null);

  // `result` is replaced with every streamed answer; the derived value only changes with the cover.
  let artwork = $derived(result.source.artwork);

  $effect(() => {
    const src = artwork;
    hue = null;
    if (!src) return;
    let stale = false;
    loadCoverHue(src).then((found) => {
      if (!stale) hue = found;
    });
    return () => {
      stale = true;
    };
  });

  $effect(() => {
    if (!tint) return;
    document.documentElement.style.setProperty('--tint', tint);
    return () => document.documentElement.style.removeProperty('--tint');
  });

  let audio: HTMLAudioElement | undefined = $state();
  let playing = $state(false);
  let previewBroken = $state(false);

  function dropPreview() {
    playing = false;
    previewBroken = true;
  }

  async function togglePreview() {
    if (!audio) return;
    if (playing) {
      audio.pause();
      return;
    }
    try {
      await audio.play();
    } catch (e) {
      // play() also rejects when a pause comes before the audio has loaded.
      if ((e as DOMException).name !== 'AbortError') dropPreview();
    }
  }

  let hasRecord = $derived(Boolean(result.source.artwork) && result.source.type !== 'artist');

  let openWebUrl = $derived(preferredLink(result, $preferredService));
  let openUrl = $derived(
    openWebUrl && $preferredService && $useDeepLinks
      ? toDeepLink($preferredService, openWebUrl)
      : openWebUrl
  );
  let openName = $derived(
    $preferredService ? ($services[$preferredService]?.name ?? $preferredService) : ''
  );
</script>

{#snippet art(className: string)}
  {#if result.source.artwork}
    <img
      class={className}
      src={result.source.artwork}
      alt={$t('cover_alt', { title: result.source.title })}
      loading="lazy"
    />
  {:else}
    <div class={[className, 'placeholder']} aria-hidden="true"></div>
  {/if}
{/snippet}

<div class={['hero', { bare: !hasRecord }]}>
  <div class="stage">
    {#if hasRecord}
      <Record spinning={playing} />
    {/if}
    {#if result.source.preview_url && !previewBroken}
      <audio
        bind:this={audio}
        src={result.source.preview_url}
        preload="none"
        onplay={() => (playing = true)}
        onpause={() => (playing = false)}
        onerror={dropPreview}
      ></audio>
      <button
        type="button"
        class="cover"
        aria-label={$t(playing ? 'preview_stop' : 'preview_play')}
        onclick={togglePreview}
      >
        {@render art('art')}
        <span class="badge" aria-hidden="true">
          <svg viewBox="0 0 24 24" width="14" height="14" fill="currentColor">
            {#if playing}
              <rect x="6" y="5" width="4" height="14" rx="1" />
              <rect x="14" y="5" width="4" height="14" rx="1" />
            {:else}
              <path d="M8 5.5v13a1 1 0 0 0 1.5.86l11-6.5a1 1 0 0 0 0-1.72l-11-6.5A1 1 0 0 0 8 5.5Z" />
            {/if}
          </svg>
        </span>
      </button>
    {:else}
      {@render art('cover')}
    {/if}
  </div>

  <div class="meta">
    <h1 class="title">{result.source.title}</h1>
    {#if result.source.type !== 'artist' && result.source.artists.length}
      <p class="artists">{result.source.artists.join(', ')}</p>
    {/if}
    {#if result.source.type === 'track' && result.source.album}
      <p class="album">
        {$t('album')}
        {#if result.source.album_url}
          <a href={`/?url=${encodeURIComponent(result.source.album_url)}`}>{result.source.album}</a>
        {:else}
          <span>{result.source.album}</span>
        {/if}
      </p>
    {/if}

    <div class={['actions', { 'has-open': openUrl, 'has-share': share }]}>
      {#if openUrl && openWebUrl}
        <div class="open">
          <a href={openUrl} target="_blank" rel="noopener noreferrer">
            {$t('open_in', { name: openName })}
          </a>
          <CopyButton
            tone="inherit"
            value={openWebUrl}
            label={$t('copy_service_link', { name: openName })}
          />
        </div>
      {/if}
      {@render share?.(result)}
    </div>
  </div>
</div>

<style>
  .hero {
    --cover: 140px;
    --record-size: 184px;
    --record-x: 124px;
    --record-y: -14px;
    display: flex;
    flex-direction: column;
    gap: 14px;
    /* Out to the column's edge and clipped there: on a 320 px phone the record would widen the page. */
    margin: 20px calc(-1 * var(--pad)) 0;
    padding-inline: var(--pad);
    overflow-x: clip;
  }
  /* No z-index, transform or animation here: the record has to sink behind the ridges. */
  .stage {
    position: relative;
    align-self: flex-start;
    flex-shrink: 0;
    width: var(--cover);
    height: var(--cover);
  }
  .stage :global(.record) {
    position: absolute;
    top: var(--record-y);
    left: var(--record-x);
    z-index: -2;
    width: var(--record-size);
    height: var(--record-size);
  }
  .cover,
  .art {
    display: block;
    width: 100%;
    height: 100%;
    border-radius: var(--r-md);
  }
  .cover {
    position: relative;
    padding: 0;
    border: 0;
    animation: rise var(--dur) var(--ease-spring);
  }
  img {
    object-fit: cover;
    background: var(--surface0);
  }
  .placeholder {
    background: var(--surface0);
  }
  button.cover {
    background: none;
    cursor: pointer;
  }
  .badge {
    position: absolute;
    right: 6px;
    bottom: 6px;
    display: grid;
    place-items: center;
    width: 28px;
    height: 28px;
    border-radius: 50%;
    background: var(--accent-text);
    color: var(--accent-contrast);
  }
  @media (hover: hover) {
    .cover:hover .badge {
      outline: 2px solid var(--accent-text);
      outline-offset: 2px;
      box-shadow: 0 0 0 2px var(--bg);
    }
  }
  .meta {
    min-width: 0;
    overflow-wrap: anywhere;
    animation: rise var(--dur) var(--ease-spring);
  }
  @keyframes rise {
    from { opacity: 0; transform: translateY(6px); }
  }
  .title {
    margin: 0;
    font-family: var(--font-display);
    font-size: 24px;
    font-weight: 700;
    line-height: 1.2;
    letter-spacing: -0.02em;
  }
  .artists,
  .album {
    margin: 0;
    color: var(--text-soft);
    line-height: 1.45;
  }
  .artists {
    margin-top: 4px;
    font-size: 0.95rem;
  }
  .album {
    font-size: 0.86rem;
  }
  .album a {
    color: inherit;
    text-underline-offset: 0.2em;
  }
  .actions {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 8px;
    margin-top: 16px;
  }
  /* The share button only arrives with the last answer; without its room the rows below would jump. */
  .actions.has-share { min-height: 48px; }
  .actions.has-open {
    --share-bg: var(--surface0);
    --share-fg: var(--text);
    --share-edge: var(--shadow-card);
  }
  .open {
    display: flex;
    /* Below this width the share button moves to its own line. */
    flex: 1 1 180px;
    align-items: center;
    min-width: 0;
    min-height: 48px;
    border-radius: var(--r-md);
    background: var(--accent-text);
    color: var(--accent-contrast);
  }
  @media (hover: hover) {
    .open:hover { outline: 2px solid var(--accent-text); outline-offset: 2px; }
  }
  .open a {
    display: flex;
    flex: 1;
    align-self: stretch;
    align-items: center;
    min-width: 0;
    padding: 4px 8px 4px 16px;
    color: inherit;
    font-size: 0.95rem;
    font-weight: 700;
    line-height: 1.25;
    text-decoration: none;
  }
  /* The global focus ring is the tint, which vanishes on the tinted bar. */
  .open a:focus-visible {
    outline-color: currentColor;
    outline-offset: -2px;
  }

  /* No room for the word next to the open bar, and on its own line the button would push the rows down. */
  @media (max-width: 359px) {
    .has-open :global(.share .label) {
      position: absolute;
      width: 1px;
      height: 1px;
      overflow: hidden;
      clip-path: inset(50%);
      white-space: nowrap;
    }
  }

  @media (min-width: 860px) {
    .hero {
      --cover: 220px;
      --record-size: 260px;
      --record-x: 150px;
      --record-y: -20px;
      flex-direction: row;
      align-items: center;
      column-gap: calc(var(--record-x) + var(--record-size) - var(--cover) + 32px);
      margin-top: 60px;
    }
    .bare { column-gap: 32px; }
    .stage { align-self: center; }
    .meta { flex: 1; }
    .title { font-size: 34px; line-height: 1.15; }
    .artists { font-size: 1.05rem; }
    .actions { margin-top: 20px; }
  }
</style>
