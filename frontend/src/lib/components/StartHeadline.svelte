<script lang="ts">
  import { t } from '#lib/i18n.ts';
</script>

<div class="headline">
  <h1>{$t('start_headline')}</h1>
  <svg class="moon" viewBox="0 0 300 300" aria-hidden="true">
    <circle class="outer" cx="150" cy="150" r="150" />
    <circle class="inner" cx="150" cy="150" r="100" />
  </svg>
</div>

<style>
  /* No z-index, transform or animation here: the moon has to sink behind the ridges. */
  .headline {
    position: relative;
    min-height: 306px;
  }
  h1 {
    margin: 0;
    font-family: var(--font-display);
    font-size: 26px;
    font-weight: 700;
    line-height: 1.2;
    letter-spacing: -0.02em;
  }
  .moon {
    position: absolute;
    top: 118px;
    right: -4px;
    z-index: -2;
    width: 208px;
    height: 208px;
    fill: var(--accent);
    pointer-events: none;
  }
  .outer { opacity: var(--moon-outer); }
  .inner { opacity: var(--moon-inner); }

  @media (min-width: 860px) {
    .headline {
      min-height: 0;
      padding-bottom: 88px;
    }
    h1 {
      max-width: 520px;
      font-size: 40px;
      line-height: 1.15;
    }
    .moon {
      top: -16px;
      right: 0;
      width: 300px;
      height: 300px;
    }
  }
</style>
