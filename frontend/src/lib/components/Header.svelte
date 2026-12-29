<script lang="ts">
  import { t } from '#lib/i18n.ts';
  import Preferences from './Preferences.svelte';
  import ThemeToggle from './ThemeToggle.svelte';
</script>

<header class="hdr">
  <div class="shell">
    <a class="brand" href="/">
      <span class="logo">
        <!-- Not the character ◐: JetBrains Mono has none, so every system would draw its own. -->
        <svg class="mark" viewBox="0 0 16 16" aria-hidden="true">
          <circle cx="8" cy="8" r="6.75" />
          <path d="M8 1.25a6.75 6.75 0 0 0 0 13.5Z" />
        </svg>
        <span class="word">link<em>hop</em>.</span>
      </span>
    </a>
    <div class="actions">
      <a class="setup-link" href="/setup">{$t('setup')}</a>
      <Preferences />
      <ThemeToggle />
    </div>
  </div>
</header>

<style>
  /* Volle Breite, opakes Mantle, borderlos, kein Scroll-Blur — wie
     Bar.qml (zen) / paul.wtf's Nav.astro. Ersetzt die schwebende
     Pill-Shell. Feste Höhe (--bar-h) statt content-getrieben: die Bar
     ERSETZT die obere Kante des Zen-Frame-Rahmens (--viewport-top). */
  .hdr {
    position: sticky;
    top: 0;
    /* Über dem Zen-Frame (z-index 60): dessen opake obere Rahmenkante
       ist --bar-h hoch und würde die Bar sonst übermalen — wie
       Nav.astro (z-index 70) auf paul.wtf. */
    z-index: 70;
    height: var(--bar-h);
    background: var(--mantle);
  }
  .shell {
    display: flex;
    justify-content: space-between;
    align-items: center;
    gap: 1rem;
    height: 100%;
    max-width: var(--shell);
    margin: 0 auto;
    padding: 0 var(--pad);
  }
  .actions {
    display: flex;
    align-items: center;
    gap: 0.5rem;
  }
  .setup-link {
    display: inline-flex;
    align-items: center;
    min-height: 44px;
    padding: 0 0.65rem;
    border-radius: var(--r-md);
    color: var(--text-soft);
    font-size: 0.84rem;
    text-decoration: none;
    transition: background var(--dur-fast) var(--ease-out), color var(--dur-fast) var(--ease-out);
  }
  .setup-link:hover {
    background: var(--surface0);
    color: var(--text);
  }
  .brand {
    display: inline-flex;
    align-items: center;
    min-height: 44px;
    color: var(--text);
    text-decoration: none;
    font-family: var(--font-display);
    font-weight: 700;
    font-size: 1.15rem;
    line-height: 1;
    letter-spacing: -0.02em;
  }
  .logo {
    display: inline-flex;
    align-items: center;
    gap: 0.5rem;
  }
  .mark {
    width: 16px;
    height: 16px;
    fill: var(--accent-text);
  }
  .mark circle {
    fill: none;
    stroke: var(--accent-text);
    stroke-width: 1.5;
  }
  .word em {
    font-style: normal;
    color: var(--accent-text);
  }
</style>
