<script lang="ts">
  import { onDestroy } from 'svelte';
  import { encode } from 'uqr';
  import { convert } from '#lib/api/client.ts';
  import { ApiError } from '#lib/api/types.ts';
  import { t } from '#lib/i18n.ts';
  import { createCopyFeedback } from '#lib/stores/copyFeedback.ts';

  interface Props {
    sourceUrl: string;
    title?: string;
  }

  let { sourceUrl, title }: Props = $props();

  type Status = 'idle' | 'loading' | 'done' | 'error';

  let status: Status = $state('idle');
  let shortUrl = $state('');
  let shareError: ApiError | null = $state(null);
  let currentController: AbortController | null = null;

  const feedback = createCopyFeedback();
  const { copied, copyFailed } = feedback;

  async function share() {
    currentController?.abort();
    const ctrl = new AbortController();
    currentController = ctrl;
    status = 'loading';
    shareError = null;
    try {
      const res = await convert(sourceUrl, { share: true, signal: ctrl.signal });
      if (ctrl.signal.aborted) return;
      const info = res.share;
      if (!info?.id) {
        shareError = new ApiError('server_error', 0, 'Antwort ohne Share-ID', sourceUrl);
        status = 'error';
        return;
      }
      shortUrl = info.url ?? `${window.location.origin}/c/${info.id}`;
      status = 'done';
    } catch (e) {
      if (ctrl.signal.aborted || (e as DOMException).name === 'AbortError') return;
      shareError = e instanceof ApiError ? e : new ApiError('server_error', 0, String(e), sourceUrl);
      status = 'error';
    } finally {
      if (currentController === ctrl) {
        currentController = null;
      }
    }
  }

  let qrOpen = $state(false);
  let qr = $derived.by(() => {
    if (!qrOpen || !shortUrl) return null;
    const { data, size } = encode(shortUrl, { border: 2 });
    let d = '';
    data.forEach((row, y) =>
      row.forEach((on, x) => {
        if (on) d += `M${x},${y}h1v1h-1z`;
      })
    );
    return { d, size };
  });

  const canSend = typeof navigator !== 'undefined' && typeof navigator.share === 'function';

  async function send() {
    try {
      await navigator.share({ title, url: shortUrl });
    } catch {
      // Dismissing the share sheet rejects the promise.
    }
  }

  async function copy() {
    if (!shortUrl) return;
    await feedback.copy(shortUrl);
  }

  onDestroy(() => {
    feedback.destroy();
    currentController?.abort();
  });
</script>

<div class={['share', { expanded: status === 'done' || status === 'error' }]}>
  {#if status === 'idle'}
    <button type="button" class="primary" onclick={share}>
      <svg
        class="icon"
        viewBox="0 0 24 24"
        fill="none"
        stroke="currentColor"
        stroke-width="2"
        stroke-linecap="round"
        stroke-linejoin="round"
        aria-hidden="true"
      >
        <path d="M12 3v12M8 7l4-4 4 4" />
        <path d="M5 12v7a2 2 0 0 0 2 2h10a2 2 0 0 0 2-2v-7" />
      </svg>
      <span class="label">{$t('share')}</span>
    </button>
  {:else if status === 'loading'}
    <button type="button" class="primary" disabled>
      <span class="spinner" aria-hidden="true"></span>
      {$t('creating_link')}
    </button>
  {:else if status === 'done'}
    <code class="short">{shortUrl}</code>
    <button type="button" class="ghost" aria-label={$t('copy_short')} onclick={copy}>
      {#if $copyFailed}
        {$t('failed')}
      {:else if $copied}
        {$t('copied')}
      {:else}
        {$t('copy')}
      {/if}
    </button>
    <button type="button" class="ghost" aria-pressed={qrOpen} onclick={() => (qrOpen = !qrOpen)}>
      {$t('qr')}
    </button>
    {#if canSend}
      <button type="button" class="ghost" onclick={send}>{$t('send')}</button>
    {/if}
    {#if qr}
      <svg
        class="qr"
        role="img"
        aria-label={$t('qr_for', { url: shortUrl })}
        viewBox={`0 0 ${qr.size} ${qr.size}`}
        shape-rendering="crispEdges"
      >
        <path d={qr.d} />
      </svg>
    {/if}
  {:else if status === 'error'}
    <span class="error">{$t('share_error')}</span>
    <button type="button" class="ghost" onclick={share}>{$t('retry')}</button>
  {/if}
</div>

<style>
  .share {
    display: flex;
    gap: 0.5rem;
    align-items: center;
    flex-wrap: wrap;
  }
  .expanded {
    flex-basis: 100%;
  }
  .primary {
    display: inline-flex;
    align-items: center;
    gap: 0.5rem;
    min-height: 48px;
    background: var(--share-bg, var(--accent-text));
    color: var(--share-fg, var(--accent-contrast));
    border: none;
    border-radius: var(--r-md);
    box-shadow: var(--share-edge, none);
    padding: 0 1.15rem;
    font: inherit;
    font-weight: 700;
    font-size: 0.95rem;
    cursor: pointer;
    transition: filter var(--dur-fast) var(--ease-out);
  }
  .icon {
    width: 16px;
    height: 16px;
  }
  @media (hover: hover) {
    .primary:not(:disabled):hover { outline: 2px solid var(--accent-text); outline-offset: 2px; }
  }
  .primary:not(:disabled):active { filter: brightness(0.95); }
  .primary:disabled { opacity: 0.7; cursor: default; }
  .spinner {
    width: 0.85em;
    height: 0.85em;
    border-radius: 50%;
    border: 2px solid currentColor;
    border-right-color: transparent;
    animation: spin 0.8s linear infinite;
  }
  @keyframes spin { to { transform: rotate(360deg); } }
  /* Chip-Rezept für die fertige Kurzlink-Anzeige: surface0, radius 8. */
  .short {
    font-family: var(--font-mono);
    font-size: 0.82rem;
    color: var(--text);
    background: var(--surface0);
    border: 0;
    border-radius: var(--r-xs);
    box-shadow: var(--shadow-card);
    padding: 0.35rem 0.9rem;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    max-width: 100%;
  }
  /* Sekundär-Button-Rezept: surface0, Hover unterstreicht. */
  .ghost {
    min-height: 44px;
    background: var(--surface0);
    border: 0;
    border-radius: var(--r-md);
    box-shadow: var(--shadow-card);
    color: var(--text);
    font: inherit;
    font-size: 0.82rem;
    font-weight: 500;
    padding: 0.35rem 0.85rem;
    text-underline-offset: 3px;
    cursor: pointer;
  }
  .ghost:hover { text-decoration: underline; }
  /* A ring, not a tinted label: as text the tint is too faint on surface0 in the light theme. */
  .ghost[aria-pressed='true'] { box-shadow: inset 0 0 0 2px var(--accent-text); }
  /* Fixed light ground with dark modules in both themes: scanners read
     inverted codes unreliably. */
  .qr {
    flex-basis: 100%;
    width: 9rem;
    max-width: 9rem;
    aspect-ratio: 1;
    background: #ececec;
    fill: #000000;
    border-radius: var(--r-md);
  }
  .error { color: var(--error); font-size: 0.88rem; }

  @media (prefers-reduced-motion: reduce) {
    .spinner { animation-duration: 1.8s; }
  }
</style>
