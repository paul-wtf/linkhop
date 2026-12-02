<script lang="ts">
  import { localePref, t, type LocalePref } from '#lib/i18n.ts';
  import {
    autoOpen,
    hiddenServices,
    preferredService,
    serviceOrder,
    useDeepLinks
  } from '#lib/stores/preferences.ts';
  import { services } from '#lib/stores/services.ts';

  let open = $state(false);

  let orderedServices = $derived.by(() => {
    const all = Object.values($services);
    const rank = new Map($serviceOrder.map((id, i) => [id, i]));
    return [...all].sort((a, b) => (rank.get(a.id) ?? 999) - (rank.get(b.id) ?? 999));
  });

  function toggleHidden(id: string) {
    hiddenServices.update((cur) =>
      cur.includes(id) ? cur.filter((x) => x !== id) : [...cur, id]
    );
  }

  function moveService(id: string, delta: -1 | 1) {
    const ids = orderedServices.map((s) => s.id);
    const i = ids.indexOf(id);
    const j = i + delta;
    if (i < 0 || j < 0 || j >= ids.length) return;
    [ids[i], ids[j]] = [ids[j], ids[i]];
    serviceOrder.set(ids);
  }

  function onFocusOut(event: FocusEvent) {
    const next = event.relatedTarget as Node | null;
    if (!next || !(event.currentTarget as HTMLElement).contains(next)) open = false;
  }

  function onKeyDown(event: KeyboardEvent) {
    if (event.key === 'Escape') open = false;
  }

  function onLanguageChange(event: Event) {
    localePref.set((event.currentTarget as HTMLSelectElement).value as LocalePref);
  }

  function onServiceChange(event: Event) {
    const id = (event.currentTarget as HTMLSelectElement).value || null;
    preferredService.set(id);
    if (!id) autoOpen.set(false);
  }
</script>

<div class="prefs" onfocusout={onFocusOut} onkeydown={onKeyDown} role="presentation">
  <button
    type="button"
    class="trigger"
    aria-label={$t('settings')}
    aria-expanded={open}
    onclick={() => (open = !open)}
  >
    <svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor"
         stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
      <line x1="4" y1="7" x2="20" y2="7" />
      <line x1="4" y1="17" x2="20" y2="17" />
      <circle cx="9" cy="7" r="2.5" fill="var(--surface0)" />
      <circle cx="15" cy="17" r="2.5" fill="var(--surface0)" />
    </svg>
  </button>

  {#if open}
    <div class="panel">
      <label class="field">
        <span>{$t('my_service')}</span>
        <select value={$preferredService ?? ''} onchange={onServiceChange}>
          <option value="">{$t('none')}</option>
          {#each Object.values($services) as service (service.id)}
            <option value={service.id}>{service.name}</option>
          {/each}
        </select>
      </label>
      <label class="check" class:is-disabled={!$preferredService}>
        <input type="checkbox" bind:checked={$autoOpen} disabled={!$preferredService} />
        <span>{$t('auto_open')}</span>
      </label>
      <label class="check">
        <input type="checkbox" bind:checked={$useDeepLinks} />
        <span>{$t('deep_links')}</span>
      </label>
      <label class="field">
        <span>{$t('language')}</span>
        <select value={$localePref} onchange={onLanguageChange}>
          <option value="auto">{$t('language_auto')}</option>
          <option value="de">Deutsch</option>
          <option value="en">English</option>
        </select>
      </label>
      {#if orderedServices.length > 0}
        <div class="field">
          <span>{$t('services_order')}</span>
          <ul class="svc-list">
            {#each orderedServices as svc, idx (svc.id)}
              <li>
                <label class="check">
                  <input
                    type="checkbox"
                    checked={!$hiddenServices.includes(svc.id)}
                    onchange={() => toggleHidden(svc.id)}
                  />
                  <span>{svc.name}</span>
                </label>
                <span class="arrows">
                  <button
                    type="button"
                    aria-label={`${svc.name}: ${$t('move_up')}`}
                    disabled={idx === 0}
                    onclick={() => moveService(svc.id, -1)}
                  >↑</button>
                  <button
                    type="button"
                    aria-label={`${svc.name}: ${$t('move_down')}`}
                    disabled={idx === orderedServices.length - 1}
                    onclick={() => moveService(svc.id, 1)}
                  >↓</button>
                </span>
              </li>
            {/each}
          </ul>
        </div>
      {/if}
    </div>
  {/if}
</div>

<style>
  .prefs { position: relative; }
  .trigger {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    width: 2.4rem;
    height: 2.4rem;
    padding: 0;
    background: var(--surface0);
    border: 0;
    border-radius: 50%;
    color: var(--text);
    cursor: pointer;
    transition: background var(--dur-fast) var(--ease-out),
                color var(--dur-fast) var(--ease-out);
  }
  .trigger:hover,
  .trigger[aria-expanded='true'] {
    background: var(--surface1);
    color: var(--accent-text);
  }
  .trigger:hover circle,
  .trigger[aria-expanded='true'] circle { fill: var(--surface1); }
  .panel {
    position: absolute;
    top: calc(100% + 0.5rem);
    right: 0;
    z-index: 80;
    display: flex;
    flex-direction: column;
    gap: 0.85rem;
    width: max-content;
    max-width: min(20rem, calc(100vw - 2rem));
    padding: 1rem;
    background: var(--base);
    border-radius: var(--r-lg);
    box-shadow: var(--shadow-card);
    font-size: 0.9rem;
  }
  .field {
    display: flex;
    flex-direction: column;
    gap: 0.35rem;
    color: var(--text-muted);
  }
  select {
    padding: 0.5rem 0.6rem;
    background: var(--surface0);
    border: 0;
    border-radius: var(--r-md);
    color: var(--text);
    font: inherit;
  }
  .check {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    color: var(--text);
  }
  .check.is-disabled { color: var(--text-dim); }
  input[type='checkbox'] { accent-color: var(--accent-text); }
  .svc-list {
    list-style: none;
    margin: 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: 0.3rem;
  }
  .svc-list li {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 0.5rem;
    font-size: 0.82rem;
  }
  .arrows {
    display: inline-flex;
    gap: 0.2rem;
  }
  .arrows button {
    border: 0;
    border-radius: var(--r-xs);
    background: var(--surface0);
    color: var(--text-muted);
    font: inherit;
    font-size: 0.75rem;
    padding: 0.1rem 0.35rem;
    cursor: pointer;
  }
  .arrows button:disabled { opacity: 0.35; cursor: default; }
  .arrows button:not(:disabled):hover { background: var(--surface1); color: var(--text); }
</style>
