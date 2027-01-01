<script lang="ts">
  import { onMount } from 'svelte';
  import { t } from '#lib/i18n.ts';
  import { preferredService } from '#lib/stores/preferences.ts';
  import Scene from '#lib/components/Scene.svelte';

  let origin = $state('https://linkhop.paul.wtf');
  let copied = $state<string | null>(null);

  onMount(() => {
    origin = window.location.origin;
  });

  let targetService = $derived($preferredService || 'tidal');
  let bookmarklet = $derived(
    `javascript:void(open('${origin}/?url='+encodeURIComponent(location.href),'_blank'))`
  );
  let shortcutUrl = $derived(`${origin}/go/${targetService}?url=<URL>`);
  let curlSnippet = $derived(
    `curl -s '${origin}/api/v1/convert?url=https://open.spotify.com/track/4cOdK2wGLETKBW3PvgPWqT' | jq`
  );

  async function copy(id: string, value: string) {
    try {
      await navigator.clipboard.writeText(value);
      copied = id;
      setTimeout(() => {
        if (copied === id) copied = null;
      }, 1500);
    } catch {
      // Clipboard unavailable.
    }
  }
</script>

<Scene>
  {#snippet sky()}
    <div class="top">
      <a class="back" href="/">{$t('back_home')}</a>
      <h1>{$t('setup_title')}</h1>
    </div>
  {/snippet}

  {#snippet ground()}
    <div class="blocks">
      <div class="block">
        <h2>Bookmarklet</h2>
        <p>Drag this button into your bookmarks bar to convert the current tab in one click:</p>
        <div class="row">
          <a class="pill" href={bookmarklet}>Open in linkhop</a>
          <button type="button" onclick={() => copy('bm', bookmarklet)}>
            {copied === 'bm' ? $t('copied') : $t('copy')}
          </button>
        </div>
      </div>

      <div class="block">
        <h2>iOS Shortcut / Raycast</h2>
        <p>
          Send any streaming URL to <code>/go/&lt;service&gt;</code> for an instant HTTP 302 redirect
          straight to your preferred service (falls back to the share card if unmatched):
        </p>
        <!-- svelte-ignore a11y_no_noninteractive_tabindex (it scrolls sideways) -->
        <pre tabindex="0"><code>{shortcutUrl}</code></pre>
        <button type="button" onclick={() => copy('sc', shortcutUrl)}>
          {copied === 'sc' ? $t('copied') : $t('copy')}
        </button>
      </div>

      <div class="block">
        <h2>Discord</h2>
        <p>
          Use <code>/linkhop &lt;url or search query&gt;</code> in any server or DM, or right-click a
          message and pick <strong>Apps → linkhop</strong>. Replies include direct service buttons and
          a share link.
        </p>
      </div>

      <div class="block">
        <h2>Browser OpenSearch</h2>
        <p>
          Add <code>{origin}/?q=%s</code> as a custom search engine in your browser (autodiscovered via
          <code>/opensearch.xml</code>) to paste URLs, ISRCs, UPCs, or text searches straight from the
          address bar.
        </p>
      </div>

      <div class="block">
        <h2>API / curl</h2>
        <!-- svelte-ignore a11y_no_noninteractive_tabindex (it scrolls sideways) -->
        <pre tabindex="0"><code>{curlSnippet}</code></pre>
        <button type="button" onclick={() => copy('curl', curlSnippet)}>
          {copied === 'curl' ? $t('copied') : $t('copy')}
        </button>
      </div>
    </div>
  {/snippet}
</Scene>

<style>
  .blocks {
    display: flex;
    flex-direction: column;
    gap: 2rem;
  }
  .top {
    display: flex;
    flex-direction: column;
    gap: 0.4rem;
  }
  .back {
    align-self: flex-start;
    display: inline-flex;
    align-items: center;
    min-height: 44px;
    color: var(--text-soft);
    font-size: 0.85rem;
    text-decoration: none;
  }
  .back:hover {
    color: var(--accent-text);
    text-decoration: underline;
    text-underline-offset: 3px;
  }
  h1 {
    margin: 0;
    font-family: var(--font-display);
    font-size: 1.5rem;
    color: var(--text);
  }
  h2 {
    margin: 0 0 0.45rem;
    font-size: 1rem;
    color: var(--text);
  }
  p {
    margin: 0 0 0.75rem;
    color: var(--text-muted);
    font-size: 0.88rem;
    line-height: 1.55;
  }
  p:last-child { margin-bottom: 0; }
  code {
    font-family: var(--font-mono);
    font-size: 0.82rem;
    padding: 0.1rem 0.35rem;
    border-radius: var(--r-xs);
    background: var(--surface0);
    color: var(--text);
  }
  pre {
    margin: 0 0 0.65rem;
    padding: 0.75rem 0.9rem;
    border-radius: var(--r-md);
    background: var(--surface0);
    overflow-x: auto;
  }
  pre code {
    padding: 0;
    background: transparent;
  }
  .row {
    display: flex;
    align-items: center;
    gap: 0.6rem;
    flex-wrap: wrap;
  }
  .pill {
    display: inline-flex;
    align-items: center;
    min-height: 44px;
    padding: 0 0.9rem;
    border-radius: var(--r-md);
    background: var(--accent-text);
    color: var(--accent-contrast);
    font-weight: 700;
    font-size: 0.85rem;
    text-decoration: none;
  }
  button {
    min-width: 44px;
    min-height: 44px;
    border: 0;
    border-radius: var(--r-md);
    background: var(--surface0);
    color: var(--text);
    font: inherit;
    font-size: 0.82rem;
    padding: 0.35rem 0.8rem;
    cursor: pointer;
  }
  button:hover {
    text-decoration: underline;
    text-underline-offset: 3px;
  }
</style>
