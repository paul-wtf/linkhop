import { render, fireEvent } from '@testing-library/svelte';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { ServiceInfo } from '#lib/api/types.ts';
import { addHistory, clearHistory, type HistoryEntry } from '#lib/stores/history.ts';
import { serviceOrder } from '#lib/stores/preferences.ts';
import { services } from '#lib/stores/services.ts';
import RecentCovers from './RecentCovers.svelte';
import ServiceStrip from './ServiceStrip.svelte';
import StartHeadline from './StartHeadline.svelte';

function entry(title: string, over: Partial<HistoryEntry> = {}): HistoryEntry {
  return {
    sourceUrl: `https://deezer/track/${title}`,
    title,
    artists: ['Kavinsky'],
    coverUrl: `https://covers/${title}.jpg`,
    timestamp: 1,
    ...over
  };
}

const info = (id: string, name: string): ServiceInfo => ({ id, name, capabilities: ['track'] });

beforeEach(() => {
  clearHistory();
  services.set({});
  serviceOrder.set([]);
});

describe('RecentCovers', () => {
  it('renders nothing without history', () => {
    const { container } = render(RecentCovers);
    expect(container.firstElementChild).toBeNull();
  });

  it('shows the newest eight', () => {
    for (let n = 1; n <= 10; n++) addHistory(entry(`Track ${n}`));
    const { getAllByRole } = render(RecentCovers);
    const buttons = getAllByRole('button');
    expect(buttons).toHaveLength(8);
    expect(buttons[0]).toHaveAccessibleName('Track 10 Kavinsky');
  });

  it('converts the cover that is chosen', async () => {
    addHistory(entry('Nightcall'));
    const onselect = vi.fn();
    const { getByRole } = render(RecentCovers, { onselect });
    const button = getByRole('button', { name: /Nightcall/ });
    await fireEvent.click(button);
    expect(onselect).toHaveBeenCalledWith({
      url: 'https://deezer/track/Nightcall',
      thumb: button.querySelector('.thumb')
    });
    expect(onselect.mock.calls[0][0].thumb).not.toBeNull();
  });

  it('draws a plain tile for an entry without a cover', () => {
    addHistory(entry('Nightcall', { coverUrl: null }));
    const { getByRole } = render(RecentCovers);
    const button = getByRole('button', { name: /Nightcall/ });
    expect(button.querySelector('.thumb.placeholder')).not.toBeNull();
    expect(button.querySelector('img')).toBeNull();
  });
});

describe('ServiceStrip', () => {
  it('names the services it shows', () => {
    services.set({ tidal: info('tidal', 'Tidal'), deezer: info('deezer', 'Deezer') });
    serviceOrder.set(['deezer', 'tidal']);
    const { getByRole } = render(ServiceStrip);
    const strip = getByRole('img', { name: 'Funktioniert mit Deezer, Tidal' });
    expect(strip.querySelectorAll('svg.service-icon')).toHaveLength(2);
  });

  it('puts services without a place in the order last, as the store lists them', () => {
    services.set({
      qobuz: info('qobuz', 'Qobuz'),
      tidal: info('tidal', 'Tidal'),
      bandcamp: info('bandcamp', 'Bandcamp')
    });
    serviceOrder.set(['tidal']);
    const { getByRole } = render(ServiceStrip);
    expect(getByRole('img')).toHaveAccessibleName('Funktioniert mit Tidal, Qobuz, Bandcamp');
  });

  it('renders nothing while the services are unknown', () => {
    const { container } = render(ServiceStrip);
    expect(container.firstElementChild).toBeNull();
  });
});

describe('StartHeadline', () => {
  it('states what the page is for', () => {
    const { container, getByRole } = render(StartHeadline);
    expect(
      getByRole('heading', { level: 1, name: 'Schick Musik an Leute, die eine andere App nutzen.' })
    ).toBeInTheDocument();
    const moon = container.querySelector('svg.moon')!;
    expect(moon).toHaveAttribute('aria-hidden', 'true');
    expect(moon.querySelectorAll('circle')).toHaveLength(2);
  });
});
