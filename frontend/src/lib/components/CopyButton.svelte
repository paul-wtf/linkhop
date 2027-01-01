<script lang="ts">
  import { onDestroy } from 'svelte';
  import { t } from '#lib/i18n.ts';
  import { createCopyFeedback } from '#lib/stores/copyFeedback.ts';

  interface Props {
    value: string;
    label: string;
    tone?: 'muted' | 'inherit';
  }

  let { value, label, tone = 'muted' }: Props = $props();

  const feedback = createCopyFeedback();
  const { copied, copyFailed } = feedback;

  onDestroy(() => feedback.destroy());
</script>

<button
  type="button"
  class={['copy', tone]}
  aria-label={$copyFailed ? $t('failed') : $copied ? $t('copied') : label}
  onclick={() => feedback.copy(value)}
>
  <svg
    viewBox="0 0 24 24"
    fill="none"
    stroke="currentColor"
    stroke-width="2"
    stroke-linecap="round"
    stroke-linejoin="round"
    aria-hidden="true"
  >
    {#if $copyFailed}
      <path d="M18 6 6 18M6 6l12 12" />
    {:else if $copied}
      <path d="M20 6 9 17l-5-5" />
    {:else}
      <rect x="8" y="8" width="14" height="14" rx="2" />
      <path d="M4 16a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h10a2 2 0 0 1 2 2" />
    {/if}
  </svg>
</button>

<style>
  .copy {
    display: grid;
    place-items: center;
    flex-shrink: 0;
    width: 44px;
    height: 44px;
    padding: 0;
    border: 0;
    border-radius: var(--r-md);
    background: transparent;
    cursor: pointer;
    transition: background var(--dur-fast) var(--ease-out);
  }
  .copy:hover {
    background: color-mix(in srgb, currentColor 20%, transparent);
  }
  .muted {
    color: var(--text-muted);
  }
  .inherit {
    color: inherit;
  }
  /* The global focus ring is the tint, which vanishes on a tinted parent. */
  .inherit:focus-visible {
    outline-color: currentColor;
    outline-offset: -2px;
  }
  svg {
    width: 16px;
    height: 16px;
  }
</style>
