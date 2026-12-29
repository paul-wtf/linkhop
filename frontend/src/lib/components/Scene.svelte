<script lang="ts">
  import type { Snippet } from 'svelte';

  interface Props {
    variant?: 'start' | 'result' | 'plain';
    sky?: Snippet;
    ground?: Snippet;
  }

  let { variant = 'plain', sky, ground }: Props = $props();
</script>

<div class="scene" data-variant={variant}>
  <section class="sky">
    <div class="ridge-clip" aria-hidden="true">
      <svg class="ridges" viewBox="0 0 1600 150" preserveAspectRatio="none">
        <path class="ridge r1" d="M0 55 L140 24 L300 49 L470 5 L640 44 L820 14 L990 47 L1160 20 L1330 51 L1470 32 L1600 54 L1600 150 L0 150 Z" />
        <path class="ridge r2" d="M0 87 L180 55 L340 80 L520 47 L720 83 L900 55 L1090 88 L1280 62 L1440 87 L1600 67 L1600 150 L0 150 Z" />
        <path class="ridge r3" d="M0 118 L200 88 L380 112 L580 83 L790 117 L1000 91 L1210 118 L1420 95 L1600 114 L1600 150 L0 150 Z" />
        <path class="ridge r4" d="M0 146 L240 126 L460 142 L700 123 L950 144 L1200 126 L1430 142 L1600 131 L1600 150 L0 150 Z" />
      </svg>
    </div>
    <div class="column">{@render sky?.()}</div>
  </section>
  <section class="ground">
    <div class="column">{@render ground?.()}</div>
  </section>
</div>

<style>
  /* Decoration sits at negative z-index: no stacking context between it and .scene. */
  .scene {
    isolation: isolate;
    display: flex;
    flex-direction: column;
    min-height: calc(100dvh - var(--bar-h));
    background: var(--sky);
  }
  .scene[data-variant='start'] { --sky-top: 28px; --sky-bottom: 140px; --ridge-h: 280px; }
  .scene[data-variant='result'] { --sky-top: 16px; --sky-bottom: 28px; --ridge-h: 190px; }
  .scene[data-variant='plain'] { --sky-top: 16px; --sky-bottom: 48px; --ridge-h: 120px; }

  .sky {
    position: relative;
    padding: var(--sky-top) 0 var(--sky-bottom);
  }
  .ridge-clip {
    position: absolute;
    right: 0;
    bottom: 0;
    left: 0;
    z-index: -1;
    height: var(--ridge-h);
    max-height: 100%;
    overflow: hidden;
    pointer-events: none;
  }
  .ridges {
    position: absolute;
    bottom: 0;
    left: 50%;
    translate: -50% 0;
    width: max(100%, 900px);
    height: var(--ridge-h);
  }
  .r1 { fill: var(--ridge-1); }
  .r2 { fill: var(--ridge-2); }
  .r3 { fill: var(--ridge-3); }
  .r4 { fill: var(--ridge-4); }

  .ground {
    flex: 1;
    padding-bottom: calc(var(--frame) + 32px);
    background: var(--ground);
  }
  .column {
    max-width: var(--shell);
    margin: 0 auto;
    padding-inline: var(--pad);
  }

  @media (min-width: 860px) {
    .scene[data-variant='start'] { --sky-top: 56px; --sky-bottom: 76px; --ridge-h: 150px; }
    .scene[data-variant='result'],
    .scene[data-variant='plain'] { --sky-top: 32px; --sky-bottom: 56px; --ridge-h: 150px; }
  }
</style>
