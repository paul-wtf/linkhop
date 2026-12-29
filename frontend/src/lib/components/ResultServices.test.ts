import { beforeEach, describe, expect, it, vi } from 'vitest';
import { render, fireEvent } from '@testing-library/svelte';
import ResultServices from './ResultServices.svelte';
import { formatLinksText } from '#lib/deepLinks.ts';
import { hiddenServices, preferredService, serviceOrder } from '#lib/stores/preferences.ts';
import { services } from '#lib/stores/services.ts';
import type { ConvertResponse, ServiceInfo } from '#lib/api/types.ts';

const result: ConvertResponse = {
  source: {
    service: 'deezer', type: 'track', id: '3', url: 'https://deezer/track/3',
    title: 'Nightcall', artists: ['Kavinsky'], artwork: '',
    isrc: 'GBK3W2600417', upc: '0602465091174'
  },
  targets: {
    spotify: { status: 'ok', url: 'https://spotify/track/1' },
    tidal: { status: 'ok_low', url: 'https://tidal/track/2' },
    apple_music: { status: 'not_found' },
    bandcamp: { status: 'error', message: 'timeout' }
  },
  cache: { hit: false, ttl_seconds: 60 }
};

const names: Record<string, string> = {
  deezer: 'Deezer',
  spotify: 'Spotify',
  tidal: 'Tidal',
  apple_music: 'Apple Music',
  bandcamp: 'Bandcamp'
};
const known: Record<string, ServiceInfo> = Object.fromEntries(
  Object.entries(names).map(([id, name]) => [id, { id, name, capabilities: ['track'] }])
);

function rowIds(container: HTMLElement): string[] {
  return [...container.querySelectorAll<HTMLElement>('[data-service-id]')].map(
    (el) => el.dataset.serviceId!
  );
}

describe('ResultServices', () => {
  let writeText: ReturnType<typeof vi.fn>;

  beforeEach(() => {
    preferredService.set(null);
    hiddenServices.set([]);
    serviceOrder.set([]);
    services.set(known);
    writeText = vi.fn().mockResolvedValue(undefined);
    Object.defineProperty(navigator, 'clipboard', {
      value: { writeText },
      configurable: true,
      writable: true
    });
  });

  it('shows a row per service that has a link', () => {
    const { container } = render(ResultServices, { props: { result } });
    expect(rowIds(container)).toEqual(['deezer', 'spotify', 'tidal']);
  });

  it('follows the stored preferences', () => {
    preferredService.set('tidal');
    serviceOrder.set(['bandcamp', 'spotify']);
    hiddenServices.set(['apple_music']);
    const { container, getByText, queryByText } = render(ResultServices, { props: { result } });
    expect(rowIds(container)).toEqual(['deezer', 'tidal', 'spotify']);
    expect(getByText('mein dienst').closest('[data-service-id]')).toHaveAttribute(
      'data-service-id',
      'tidal'
    );
    expect(queryByText(/Apple Music/)).toBeNull();
  });

  it('shows a busy row for a service that has not answered', () => {
    const { container } = render(ResultServices, {
      props: { result: { ...result, targets: {} }, pending: ['qobuz'] }
    });
    expect(rowIds(container)).toEqual(['deezer', 'qobuz']);
    expect(container.querySelector('[data-service-id="qobuz"]')).toHaveAttribute('aria-busy', 'true');
  });

  it('names the services without a link in one line', () => {
    const { getByText } = render(ResultServices, { props: { result } });
    expect(getByText('Nicht bei Apple Music · Bandcamp fehlgeschlagen')).toHaveAttribute(
      'title',
      expect.stringContaining('timeout')
    );
  });

  it('has no such line when everything matched', () => {
    const { container } = render(ResultServices, {
      props: { result: { ...result, targets: { spotify: result.targets.spotify } } }
    });
    expect(container.querySelector('.fold')).toBeNull();
  });

  it('falls back to service ids while the services are unknown', () => {
    services.set({});
    const { getByText } = render(ResultServices, { props: { result } });
    expect(getByText('Nicht bei apple_music · bandcamp fehlgeschlagen')).toBeInTheDocument();
  });

  it('copes with nothing matched', () => {
    const ids = ['spotify', 'tidal', 'apple_music', 'bandcamp', 'qobuz', 'soundcloud', 'youtube_music'];
    const targets = Object.fromEntries(ids.map((id) => [id, { status: 'not_found' as const }]));
    const { container, getByText } = render(ResultServices, {
      props: { result: { ...result, targets } }
    });
    expect(rowIds(container)).toEqual(['deezer']);
    expect(
      getByText('Nicht bei Spotify, Tidal, Apple Music, Bandcamp, qobuz, soundcloud, youtube_music')
    ).toBeInTheDocument();
  });

  it('shows every matched service without a preferred one', () => {
    const { container } = render(ResultServices, { props: { result } });
    expect(rowIds(container)).toEqual(expect.arrayContaining(['spotify', 'tidal']));
  });

  it('copies all links as a list', async () => {
    const { getByRole, findByRole } = render(ResultServices, { props: { result } });
    await fireEvent.click(getByRole('button', { name: 'Alle Links kopieren' }));
    expect(writeText).toHaveBeenCalledWith(formatLinksText(result, (id) => names[id] ?? id));
    expect(await findByRole('button', { name: 'Kopiert' })).toBeInTheDocument();
  });

  it('copies an identifier', async () => {
    const { getByRole, findByRole } = render(ResultServices, { props: { result } });
    await fireEvent.click(getByRole('button', { name: 'ISRC GBK3W2600417' }));
    expect(writeText).toHaveBeenCalledWith('GBK3W2600417');
    expect(await findByRole('button', { name: 'ISRC GBK3W2600417 · Kopiert' })).toBeInTheDocument();
    expect(getByRole('button', { name: 'UPC 0602465091174' })).toBeInTheDocument();
  });

  it('shows no status on an identifier whose copy is still pending', async () => {
    const { getByRole, findByRole } = render(ResultServices, { props: { result } });
    await fireEvent.click(getByRole('button', { name: 'ISRC GBK3W2600417' }));
    await findByRole('button', { name: 'ISRC GBK3W2600417 · Kopiert' });
    writeText.mockReturnValue(new Promise(() => {}));
    await fireEvent.click(getByRole('button', { name: /^UPC/ }));
    expect(getByRole('button', { name: /^UPC/ })).toHaveTextContent(/^UPC 0602465091174$/);
  });

  it('says so when the clipboard write fails', async () => {
    writeText.mockRejectedValue(new Error('denied'));
    const { getByRole, findByRole } = render(ResultServices, { props: { result } });
    await fireEvent.click(getByRole('button', { name: 'Alle Links kopieren' }));
    expect(await findByRole('button', { name: 'Fehlgeschlagen' })).toBeInTheDocument();
    await fireEvent.click(getByRole('button', { name: 'ISRC GBK3W2600417' }));
    expect(
      await findByRole('button', { name: 'ISRC GBK3W2600417 · Fehlgeschlagen' })
    ).toBeInTheDocument();
  });

  it('splits the rows and the fold line into two even columns', () => {
    const { spotify, bandcamp } = result.targets;
    const { container } = render(ResultServices, {
      props: { result: { ...result, targets: { spotify, bandcamp } } }
    });
    expect(rowIds(container)).toHaveLength(2);
    expect(container.querySelector<HTMLElement>('.list')!.style.getPropertyValue('--rows')).toBe('2');
  });

  it('offers no identifier the source lacks', () => {
    const source = { ...result.source, isrc: null, upc: null };
    const { queryByRole } = render(ResultServices, { props: { result: { ...result, source } } });
    expect(queryByRole('button', { name: /ISRC|UPC/ })).toBeNull();
  });
});
