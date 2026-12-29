<script lang="ts">
  import { t } from '#lib/i18n.ts';
  import { services } from '#lib/stores/services.ts';
  import { preferredService, useDeepLinks } from '#lib/stores/preferences.ts';
  import { toDeepLink } from '#lib/deepLinks.ts';
  import { downloadText, toCsv, toJson, toM3u } from '#lib/playlistExport.ts';
  import type { PlaylistMeta, PlaylistResponse, PlaylistTrackResult } from '#lib/api/types.ts';

  interface Props {
    meta: PlaylistMeta;
    tracks: PlaylistTrackResult[];
    streaming?: boolean;
    totalExpected?: number;
  }

  let { meta, tracks, streaming = false, totalExpected = 0 }: Props = $props();

  let exportService = $state('');
  let effectiveExportService = $derived(exportService || $preferredService || meta.service);

  let serviceIds = $derived(Object.keys($services));
  let safeSlug = $derived(
    meta.title
      .toLowerCase()
      .replace(/[^a-z0-9]+/g, '-')
      .replace(/^-|-$/g, '') || 'playlist'
  );

  function asResponse(): PlaylistResponse {
    return { playlist: meta, tracks };
  }

  function exportM3u() {
    downloadText(`${safeSlug}.m3u`, toM3u(asResponse(), effectiveExportService), 'audio/x-mpegurl');
  }

  function exportCsv() {
    const ids = serviceIds.length ? serviceIds : [meta.service];
    downloadText(`${safeSlug}.csv`, toCsv(asResponse(), ids), 'text/csv;charset=utf-8');
  }

  function exportJson() {
    downloadText(`${safeSlug}.json`, toJson(asResponse()), 'application/json');
  }

  function linkHref(service: string, url: string): string {
    return $useDeepLinks ? toDeepLink(service, url) : url;
  }
</script>

<section class="playlist">
  <header class="pl-head">
    {#if meta.artwork}
      <img class="cover" src={meta.artwork} alt="" />
    {/if}
    <div class="pl-meta">
      <span class="kicker">{$t('playlist_label')} · {$services[meta.service]?.name ?? meta.service}</span>
      <h2><a href={meta.url} target="_blank" rel="noopener noreferrer">{meta.title}</a></h2>
      <p class="sub">
        {#if meta.owner}{meta.owner} · {/if}
        {#if streaming && totalExpected > 0}
          {$t('playlist_progress', { done: tracks.length, total: totalExpected })}
        {:else if meta.truncated}
          {$t('playlist_truncated', { shown: tracks.length, total: meta.total_tracks })}
        {:else}
          {tracks.length}
        {/if}
      </p>
    </div>
  </header>

  {#if !streaming && tracks.length > 0}
    <div class="export-bar">
      {#if serviceIds.length > 0}
        <select bind:value={exportService} aria-label={$t('my_service')}>
          <option value="">{$services[effectiveExportService]?.name ?? effectiveExportService}</option>
          {#each serviceIds as sid (sid)}
            <option value={sid}>{$services[sid]?.name ?? sid}</option>
          {/each}
        </select>
      {/if}
      <button type="button" onclick={exportM3u}>{$t('export_m3u')}</button>
      <button type="button" onclick={exportCsv}>{$t('export_csv')}</button>
      <button type="button" onclick={exportJson}>{$t('export_json')}</button>
    </div>
  {/if}

  <ol class="tracks">
    {#each tracks as item (item.index)}
      <li class="track" class:is-error={item.status === 'error'}>
        <div class="t-head">
          <span class="num">{item.index + 1}</span>
          <div class="t-text">
            <div class="t-title">{item.title}</div>
            {#if item.artists.length > 0}
              <div class="t-artist">{item.artists.join(', ')}</div>
            {/if}
          </div>
        </div>
        {#if item.status === 'ok' && item.result}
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
        {:else if item.error}
          <span class="err">{item.error.message}</span>
        {/if}
      </li>
    {/each}
  </ol>
</section>

<style>
  .playlist {
    display: flex;
    flex-direction: column;
    gap: 1rem;
  }
  .pl-head {
    display: flex;
    align-items: center;
    gap: 1rem;
  }
  .cover {
    width: 64px;
    height: 64px;
    border-radius: 8px;
    object-fit: cover;
    flex-shrink: 0;
  }
  .pl-meta {
    min-width: 0;
  }
  .kicker {
    font-size: 0.72rem;
    text-transform: uppercase;
    letter-spacing: 0.06em;
    color: var(--text-dim);
  }
  .pl-meta h2 {
    margin: 0;
    font-size: 1.15rem;
  }
  .pl-meta h2 a {
    display: inline-flex;
    align-items: center;
    min-width: 44px;
    min-height: 44px;
    color: inherit;
    text-decoration: none;
  }
  .pl-meta h2 a:hover {
    text-decoration: underline;
  }
  .sub {
    margin: 0;
    font-size: 0.82rem;
    color: var(--text-muted);
  }
  .export-bar {
    display: flex;
    flex-wrap: wrap;
    gap: 0.5rem;
    align-items: center;
  }
  .export-bar select,
  .export-bar button {
    min-width: 44px;
    min-height: 44px;
    font: inherit;
    font-size: 0.82rem;
    padding: 0.4rem 0.75rem;
    border: 0;
    border-radius: var(--r-sm, 6px);
    background: var(--surface0);
    color: var(--text);
    cursor: pointer;
  }
  .export-bar button:hover {
    background: var(--surface1);
  }
  .tracks {
    list-style: none;
    margin: 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
  }
  .track {
    min-height: 44px;
    background: var(--surface0);
    border-radius: var(--r-md);
    padding: 0.75rem 0.9rem;
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
  }
  .t-head {
    display: flex;
    align-items: baseline;
    gap: 0.65rem;
    min-width: 0;
  }
  .num {
    font-size: 0.78rem;
    color: var(--text-soft);
    min-width: 1.4rem;
    text-align: right;
  }
  .t-text {
    min-width: 0;
  }
  .t-title {
    font-weight: 600;
    font-size: 0.92rem;
  }
  .t-artist {
    font-size: 0.8rem;
    color: var(--text-soft);
  }
  .links {
    display: flex;
    flex-wrap: wrap;
    gap: 0.35rem;
    padding-left: 2.05rem;
  }
  .chip {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    min-width: 44px;
    min-height: 44px;
    font-size: 0.75rem;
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
  .err {
    font-size: 0.78rem;
    color: var(--error);
    padding-left: 2.05rem;
  }
</style>
