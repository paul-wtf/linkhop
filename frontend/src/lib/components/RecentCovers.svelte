<script lang="ts">
  import { t } from '#lib/i18n.ts';
  import { history } from '#lib/stores/history.ts';

  interface Props {
    onselect?: (detail: { url: string; thumb?: HTMLElement }) => void;
  }

  let { onselect }: Props = $props();

  let entries = $derived($history.slice(0, 8));

  function select(url: string, event: MouseEvent) {
    const thumb = (event.currentTarget as HTMLElement).querySelector<HTMLElement>('.thumb');
    onselect?.({ url, thumb: thumb ?? undefined });
  }

  function reveal(event: FocusEvent) {
    const button = event.currentTarget as HTMLElement;
    // Browsers leave a half-visible button where it is, which cuts its focus ring. A pointer
    // press must not scroll, or the click lands next to the cover.
    if (button.matches(':focus-visible')) {
      // 'start' is a snap point; 'nearest' can fall between two and snap back.
      button.scrollIntoView({ block: 'nearest', inline: 'start' });
    }
  }
</script>

{#if entries.length}
  <ul class="recent" aria-label={$t('recent')}>
    {#each entries as entry (entry.sourceUrl)}
      <li>
        <button type="button" onclick={(event) => select(entry.sourceUrl, event)} onfocus={reveal}>
          {#if entry.coverUrl}
            <img class="thumb" src={entry.coverUrl} alt="" loading="lazy" />
          {:else}
            <span class="thumb placeholder" aria-hidden="true"></span>
          {/if}
          <span class="title">{entry.title}</span>
          {#if entry.artists.length}
            <span class="artists">{entry.artists.join(', ')}</span>
          {/if}
        </button>
      </li>
    {/each}
  </ul>
{/if}

<style>
  .recent {
    --cover: 100px;
    /* A scrolling box clips at its edge; this keeps the focus ring inside it. */
    --ring: 4px;
    /* The row is lifted into the sky, whose box would otherwise take the clicks. */
    position: relative;
    display: flex;
    gap: 12px;
    margin: calc(-1 * (var(--cover) + var(--ring))) calc(-1 * var(--pad)) 0 calc(-1 * var(--ring));
    padding: var(--ring) var(--pad) var(--ring) var(--ring);
    overflow-x: auto;
    scroll-snap-type: x mandatory;
    scroll-padding: 0 var(--pad) 0 var(--ring);
    scrollbar-width: none;
    list-style: none;
  }
  li {
    flex: none;
    scroll-snap-align: start;
  }
  button {
    display: flex;
    flex-direction: column;
    width: var(--cover);
    padding: 0;
    border: 0;
    background: none;
    color: var(--text);
    font: inherit;
    line-height: 1.3;
    text-align: left;
    cursor: pointer;
  }
  .thumb {
    width: var(--cover);
    height: var(--cover);
    margin-bottom: 8px;
    border-radius: var(--r-md);
    object-fit: cover;
    background: var(--surface0);
    transition: filter var(--dur-fast) var(--ease-out);
  }
  button:hover .thumb { filter: brightness(1.08); }
  .title,
  .artists {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .title {
    font-size: 0.86rem;
    font-weight: 700;
  }
  .artists {
    color: var(--text-muted);
    font-size: 0.78rem;
  }

  @media (min-width: 860px) {
    .recent {
      --cover: 136px;
      gap: 30px;
      margin: calc(-1 * (44px + var(--ring))) 0 0 calc(-1 * var(--ring));
      padding-right: 0;
      overflow: visible;
    }
    li:nth-child(n + 6) { display: none; }
  }
</style>
