<script lang="ts">
  interface Props {
    spinning?: boolean;
  }

  let { spinning = false }: Props = $props();
</script>

<svg class={['record', { spinning }]} viewBox="0 0 100 100" aria-hidden="true">
  <circle class="disc" cx="50" cy="50" r="50" />
  {#each [44.5, 39, 33.5, 28.25, 22.85] as r (r)}
    <circle class="groove" cx="50" cy="50" {r} />
  {/each}
  <!-- Without one uneven spot the rotation would not show. -->
  <path class="groove glint" d="M50 11 A39 39 0 0 1 83.77 30.5" />
  <circle class="label" cx="50" cy="50" r="16.3" />
  <circle class="hole" cx="50" cy="50" r="2.2" />
</svg>

<style>
  .disc {
    fill: var(--accent-text);
    fill-opacity: var(--disc);
  }
  .groove {
    fill: none;
    stroke: var(--accent-text);
    stroke-opacity: var(--groove);
    vector-effect: non-scaling-stroke;
  }
  .glint {
    stroke-opacity: calc(2 * var(--groove));
  }
  .label {
    fill: var(--accent-text);
  }
  .hole {
    fill: var(--sky);
  }
  .spinning {
    animation: spin 2.6s linear infinite;
  }
  @keyframes spin {
    to { transform: rotate(360deg); }
  }
</style>
