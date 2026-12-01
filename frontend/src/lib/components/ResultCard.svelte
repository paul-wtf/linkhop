<script lang="ts">
  import { onDestroy } from 'svelte';
  import type { ConvertResponse } from '#lib/api/types.ts';
  import { accentFor, hslCss, loadCoverHue, type Hue } from '#lib/coverColor.ts';
  import { formatLinksText, toDeepLink } from '#lib/deepLinks.ts';
  import { t } from '#lib/i18n.ts';
  import { preferredLink } from '#lib/preferred.ts';
  import { createCopyFeedback } from '#lib/stores/copyFeedback.ts';
  import { preferredService, useDeepLinks } from '#lib/stores/preferences.ts';
  import { services } from '#lib/stores/services.ts';
  import { effectiveTheme } from '#lib/stores/theme.ts';
  import ServiceList from './ServiceList.svelte';

  interface Props {
    result: ConvertResponse;
    pending?: string[];
    share?: import('svelte').Snippet<[ConvertResponse]>;
  }

  let { result, pending = [], share }: Props = $props();

  let hue: Hue | null = $state(null);
  let tint = $derived(hue ? hslCss(accentFor(hue, $effectiveTheme)) : null);

  $effect(() => {
    const src = result.source.artwork;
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
    document.documentElement.style.setProperty('--moon', tint);
    return () => document.documentElement.style.removeProperty('--moon');
  });

  let audio: HTMLAudioElement | undefined = $state();
  let playing = $state(false);
  let previewBroken = $state(false);

  async function togglePreview() {
    if (!audio) return;
    if (playing) {
      audio.pause();
      playing = false;
      return;
    }
    try {
      await audio.play();
      playing = true;
    } catch {
      previewBroken = true;
    }
  }

  const idFeedback = createCopyFeedback();
  const { copied: idCopied } = idFeedback;
  let copiedIdKind = $state<'isrc' | 'upc' | null>(null);

  const fmtFeedback = createCopyFeedback();
  const { copied: fmtCopied } = fmtFeedback;

  async function copyIdentifier(kind: 'isrc' | 'upc', value: string) {
    copiedIdKind = kind;
    await idFeedback.copy(value);
  }

  async function copyFormatted() {
    const text = formatLinksText(result, (id) => $services[id]?.name ?? id);
    await fmtFeedback.copy(text);
  }

  onDestroy(() => {
    idFeedback.destroy();
    fmtFeedback.destroy();
  });

  let rawOpenUrl = $derived(preferredLink(result, $preferredService));
  let openUrl = $derived(
    rawOpenUrl && $preferredService && $useDeepLinks
      ? toDeepLink($preferredService, rawOpenUrl)
      : rawOpenUrl
  );
  let openName = $derived(
    $preferredService ? ($services[$preferredService]?.name ?? $preferredService) : ''
  );
</script>

<article class="card" style:--accent={tint} style:--accent-text={tint}>
  <div class="stage">
    {#if result.source.artwork}
      {#if result.source.type !== 'artist'}
        <div class="record" class:spinning={playing} aria-hidden="true"></div>
      {/if}
      <img
        class="cover"
        src={result.source.artwork}
        alt={$t('cover_alt', { title: result.source.title })}
        loading="lazy"
      />
    {:else}
      <div class="cover placeholder" aria-hidden="true"></div>
    {/if}
    {#if result.source.preview_url && !previewBroken}
      <audio
        bind:this={audio}
        src={result.source.preview_url}
        preload="none"
        onended={() => (playing = false)}
        onerror={() => (previewBroken = true)}
      ></audio>
      <button
        type="button"
        class="preview"
        aria-label={$t(playing ? 'preview_stop' : 'preview_play')}
        onclick={togglePreview}
      >
        <svg viewBox="0 0 24 24" width="16" height="16" fill="currentColor" aria-hidden="true">
          {#if playing}
            <rect x="6" y="5" width="4" height="14" rx="1" />
            <rect x="14" y="5" width="4" height="14" rx="1" />
          {:else}
            <path d="M8 5.5v13a1 1 0 0 0 1.5.86l11-6.5a1 1 0 0 0 0-1.72l-11-6.5A1 1 0 0 0 8 5.5Z" />
          {/if}
        </svg>
      </button>
    {/if}
  </div>

  <div class="meta">
    <h2 class="title">{result.source.title}</h2>
    {#if result.source.artists.length}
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

    {#if result.source.isrc || result.source.upc}
      <div class="identifiers">
        {#if result.source.isrc}
          <button
            type="button"
            class="id-chip"
            title={$t('copy_isrc')}
            onclick={() => result.source.isrc && copyIdentifier('isrc', result.source.isrc)}
          >
            ISRC: {result.source.isrc}{#if $idCopied && copiedIdKind === 'isrc'} · {$t('copied')}{/if}
          </button>
        {/if}
        {#if result.source.upc}
          <button
            type="button"
            class="id-chip"
            title={$t('copy_upc')}
            onclick={() => result.source.upc && copyIdentifier('upc', result.source.upc)}
          >
            UPC: {result.source.upc}{#if $idCopied && copiedIdKind === 'upc'} · {$t('copied')}{/if}
          </button>
        {/if}
      </div>
    {/if}

    {#if openUrl}
      <a class="open" href={openUrl} target="_blank" rel="noopener noreferrer">
        {$t('open_in', { name: openName })}
      </a>
    {/if}
    <ServiceList
      sourceService={result.source.service}
      sourceUrl={result.source.url}
      targets={result.targets ?? {}}
      {pending}
    />

    <div class="card-footer">
      {@render share?.(result)}
      <button type="button" class="copy-formatted" onclick={copyFormatted}>
        {$fmtCopied ? $t('copied') : $t('copy_formatted')}
      </button>
    </div>
  </div>
</article>

<style>
  /* Fenster-Primitiv: opak (base), borderlos, Schatten nur hier — die
     ResultCard ist die einzige freie Card auf der Seite. Der blaue
     Blur-„Bleed" hinter dem Cover war Liquid-Glass-Vokabular und
     entfällt ersatzlos. */
  .card {
    position: relative;
    display: flex;
    gap: 1.25rem;
    padding: 1.25rem;
    background: var(--base);
    border-radius: var(--r-xl);
    box-shadow: var(--shadow-card);
    overflow: hidden;
    animation: card-in var(--dur) var(--ease-spring);
  }
  @keyframes card-in {
    from { opacity: 0; transform: translateY(6px); }
    to   { opacity: 1; transform: translateY(0); }
  }
  .stage {
    position: relative;
    flex-shrink: 0;
    width: 138px;
    height: 138px;
  }
  /* A record is black in either theme, so these two are not theme tokens. */
  .record {
    --vinyl: #11111b;
    --groove: #1e1e2e;
    position: absolute;
    inset: 4%;
    border-radius: 50%;
    background:
      radial-gradient(circle, var(--accent-text) 0 14%, var(--vinyl) 14.5% 17%, transparent 17.5%),
      conic-gradient(
        transparent 0 40deg, rgb(255 255 255 / 0.14) 55deg, transparent 70deg 220deg,
        rgb(255 255 255 / 0.14) 235deg, transparent 250deg
      ),
      repeating-radial-gradient(circle, var(--vinyl) 0 2px, var(--groove) 2px 3px);
    transition: transform var(--dur) var(--ease-spring);
  }
  .stage:hover .record,
  .record.spinning {
    transform: translateX(13%);
  }
  .record.spinning {
    animation: spin 2.6s linear infinite;
  }
  @keyframes spin {
    from { transform: translateX(13%) rotate(0deg); }
    to   { transform: translateX(13%) rotate(360deg); }
  }
  .cover {
    position: relative;
    width: 100%;
    height: 100%;
    border-radius: var(--r-md);
    object-fit: cover;
    background: var(--surface0);
  }
  .placeholder {
    background: var(--surface0);
  }
  .preview {
    position: absolute;
    right: 0.4rem;
    bottom: 0.4rem;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    width: 2.2rem;
    height: 2.2rem;
    padding: 0;
    background: var(--accent-text);
    color: var(--accent-contrast);
    border: 0;
    border-radius: 50%;
    cursor: pointer;
    transition: filter var(--dur-fast) var(--ease-out);
  }
  .preview:hover { filter: brightness(1.12); }
  .meta {
    display: flex;
    flex-direction: column;
    gap: 0.3rem;
    flex: 1;
    min-width: 0;
  }
  .title {
    margin: 0;
    font-family: var(--font-display);
    font-weight: 700;
    font-size: 1.4rem;
    line-height: 1.15;
    letter-spacing: -0.02em;
    color: var(--text);
    overflow-wrap: anywhere;
  }
  .artists {
    margin: 0;
    color: var(--text-muted);
    font-size: 0.95rem;
  }
  .album {
    margin: 0;
    color: var(--text-dim);
    font-size: 0.85rem;
  }
  .album a {
    color: var(--text-muted);
    text-decoration: underline;
    text-underline-offset: 0.2em;
    transition: color var(--dur-fast) var(--ease-out);
  }
  .album a:hover { color: var(--accent-text); }

  .identifiers {
    display: flex;
    flex-wrap: wrap;
    gap: 0.35rem;
    margin-top: 0.15rem;
  }
  .id-chip {
    border: 0;
    border-radius: var(--r-xs);
    background: var(--surface0);
    color: var(--text-muted);
    font-family: var(--font-mono);
    font-size: 0.72rem;
    padding: 0.15rem 0.5rem;
    cursor: pointer;
    transition: color var(--dur-fast) var(--ease-out), background var(--dur-fast) var(--ease-out);
  }
  .id-chip:hover {
    background: var(--surface1);
    color: var(--accent-text);
  }

  .open {
    align-self: flex-start;
    margin-top: 0.35rem;
    padding: 0.55rem 1.2rem;
    background: var(--accent-text);
    color: var(--accent-contrast);
    border-radius: var(--r-md);
    font-weight: 700;
    font-size: 0.9rem;
    text-decoration: none;
    transition: filter var(--dur-fast) var(--ease-out);
  }
  .open:hover { filter: brightness(1.12); }
  .card-footer {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.5rem;
  }
  .copy-formatted {
    margin-top: 1rem;
    padding: 0.35rem 0.85rem;
    border: 0;
    border-radius: var(--r-md);
    background: var(--surface0);
    color: var(--text-muted);
    font: inherit;
    font-size: 0.82rem;
    cursor: pointer;
    transition: background var(--dur-fast) var(--ease-out), color var(--dur-fast) var(--ease-out);
  }
  .copy-formatted:hover {
    background: var(--surface1);
    color: var(--accent-text);
  }
  @media (max-width: 639px) {
    .card { flex-direction: column; align-items: center; text-align: center; padding: 1.1rem; }
    .stage { width: 100%; max-width: 220px; height: auto; aspect-ratio: 1 / 1; }
    .meta { width: 100%; text-align: left; }
  }
</style>
