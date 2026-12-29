<script lang="ts">
  import { t } from '#lib/i18n.ts';

  interface Props {
    part: 'sky' | 'ground';
  }

  let { part }: Props = $props();
</script>

{#if part === 'sky'}
  <div class="hero" role="status" aria-busy="true" aria-label={$t('loading')}>
    <div class="cover shimmer"></div>
    <div class="meta">
      <div class="title shimmer"></div>
      <div class="artists shimmer"></div>
      <div class="action shimmer"></div>
    </div>
  </div>
{:else}
  <div class="rows" aria-hidden="true">
    {#each { length: 4 }, i (i)}
      <div class="bar shimmer"></div>
    {/each}
  </div>
{/if}

<style>
  /* Margin, cover size and text offset repeat ResultHero, so nothing jumps when it takes over. */
  .hero {
    display: flex;
    flex-direction: column;
    gap: 14px;
    margin-top: 20px;
  }
  .cover {
    align-self: flex-start;
    flex-shrink: 0;
    width: 140px;
    height: 140px;
    border-radius: var(--r-md);
    view-transition-name: cover;
  }
  /* Flex keeps the margins below from collapsing. */
  .meta {
    display: flex;
    flex-direction: column;
  }
  .title {
    width: 60%;
    height: 23px;
    margin-block: 3px;
    border-radius: var(--r-xs);
  }
  .artists {
    width: 40%;
    height: 14px;
    margin-block: 8px 4px;
    border-radius: var(--r-xs);
  }
  .action {
    height: 48px;
    /* Includes the room of a track's album line. */
    margin-top: 36px;
    border-radius: var(--r-md);
  }
  .rows {
    display: flex;
    flex-direction: column;
    gap: 4px;
  }
  .bar {
    height: 48px;
    border-radius: var(--r-md);
  }

  /* Shimmer wandert von surface0 zu surface1 — kein Blur, keine
     Akzentfarbe im Chrome. */
  .shimmer {
    background:
      linear-gradient(
        100deg,
        var(--from, var(--surface0)) 0%,
        var(--from, var(--surface0)) 40%,
        var(--to, var(--surface1)) 50%,
        var(--from, var(--surface0)) 60%,
        var(--from, var(--surface0)) 100%
      );
    background-size: 200% 100%;
    animation: shimmer 1.6s ease-in-out infinite;
  }
  /* Latte surface0 is nearly the colour of the back ridge and vanishes on it. */
  :global([data-theme='light']) .hero .shimmer {
    --from: var(--surface1);
    --to: var(--surface0);
  }

  @keyframes shimmer {
    0%   { background-position: 200% 0; }
    100% { background-position: -200% 0; }
  }

  @media (min-width: 860px) {
    .hero {
      flex-direction: row;
      align-items: center;
      /* Record offset + record - cover + 32 px, as in ResultHero. */
      column-gap: calc(150px + 260px - 220px + 32px);
      margin-top: 60px;
    }
    .cover {
      align-self: center;
      width: 220px;
      height: 220px;
    }
    .meta { flex: 1; }
    .title { height: 31px; margin-block: 4px; }
    .action { margin-top: 40px; }
  }

  @media (prefers-reduced-motion: reduce) {
    .shimmer { animation: none; }
  }
</style>
