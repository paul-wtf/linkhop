import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { render, fireEvent, waitFor } from '@testing-library/svelte';
import { createRawSnippet } from 'svelte';
import ResultHero from './ResultHero.svelte';
import * as coverColor from '#lib/coverColor.ts';
import { preferredService, useDeepLinks } from '#lib/stores/preferences.ts';
import { services } from '#lib/stores/services.ts';
import type { ConvertResponse } from '#lib/api/types.ts';

const result: ConvertResponse = {
  source: {
    service: 'deezer', type: 'track', id: '3', url: 'https://deezer/track/3',
    title: 'Nightcall', artists: ['Kavinsky'], artwork: ''
  },
  targets: {
    tidal: { status: 'ok', url: 'https://tidal/track/2' },
    spotify: { status: 'not_found' }
  },
  cache: { hit: false, ttl_seconds: 60 }
};

// jsdom plays nothing. A browser reports both through events, `play` before anything has loaded.
function mockPlayback() {
  const media = HTMLMediaElement.prototype;
  return {
    play: vi.spyOn(media, 'play').mockImplementation(async function (this: HTMLMediaElement) {
      this.dispatchEvent(new Event('play'));
    }),
    pause: vi.spyOn(media, 'pause').mockImplementation(function (this: HTMLMediaElement) {
      this.dispatchEvent(new Event('pause'));
    })
  };
}

describe('ResultHero', () => {
  beforeEach(() => {
    preferredService.set(null);
    services.set({ tidal: { id: 'tidal', name: 'Tidal', capabilities: ['track'] } });
    Object.defineProperty(navigator, 'clipboard', {
      value: { writeText: vi.fn().mockResolvedValue(undefined) },
      configurable: true,
      writable: true
    });
  });
  afterEach(() => useDeepLinks.set(false));

  it('titles the page with the track', () => {
    const { getByRole } = render(ResultHero, { props: { result } });
    expect(getByRole('heading', { level: 1, name: 'Nightcall' })).toBeInTheDocument();
  });

  it('names an artist once', () => {
    const artist: ConvertResponse = {
      ...result,
      source: { ...result.source, type: 'artist', title: 'Kavinsky' }
    };
    const { getAllByText } = render(ResultHero, { props: { result: artist } });
    expect(getAllByText('Kavinsky')).toHaveLength(1);
  });

  it('offers no open button without a preferred service', () => {
    const { queryByRole } = render(ResultHero, { props: { result } });
    expect(queryByRole('link', { name: /öffnen/i })).toBeNull();
  });

  it('links straight to the preferred service', () => {
    preferredService.set('tidal');
    const { getByRole } = render(ResultHero, { props: { result } });
    expect(getByRole('link', { name: 'In Tidal öffnen' })).toHaveAttribute(
      'href',
      'https://tidal/track/2'
    );
  });

  it('uses the source link when the source is the preferred service', () => {
    preferredService.set('deezer');
    const { getByRole } = render(ResultHero, { props: { result } });
    expect(getByRole('link', { name: /In deezer öffnen/i })).toHaveAttribute(
      'href',
      'https://deezer/track/3'
    );
  });

  it('offers no open button when the preferred service has no match', () => {
    preferredService.set('spotify');
    const { queryByRole } = render(ResultHero, { props: { result } });
    expect(queryByRole('link', { name: /öffnen/i })).toBeNull();
  });

  it('copies the link of the preferred service from the open bar', async () => {
    preferredService.set('tidal');
    useDeepLinks.set(true);
    const { getByRole, container } = render(ResultHero, { props: { result } });
    expect(getByRole('link', { name: 'In Tidal öffnen' })).toHaveAttribute('href', 'tidal://track/2');
    await fireEvent.click(getByRole('button', { name: 'Tidal-Link kopieren' }));
    expect(navigator.clipboard.writeText).toHaveBeenCalledWith('https://tidal/track/2');
    expect(container.querySelector('.actions')).toHaveClass('has-open');
  });

  it('leaves the share button its accent without a preferred service', () => {
    const { container } = render(ResultHero, { props: { result } });
    expect(container.querySelector('.actions')).not.toHaveClass('has-open');
  });

  it('puts the share snippet last among the actions', () => {
    preferredService.set('tidal');
    const share = createRawSnippet<[ConvertResponse]>((res) => ({
      render: () => `<span class="shared">${res().source.url}</span>`
    }));
    const { container } = render(ResultHero, { props: { result, share } });
    const last = container.querySelector('.actions')!.lastElementChild;
    expect(last).toHaveClass('shared');
    expect(last).toHaveTextContent('https://deezer/track/3');
  });

  describe('preview', () => {
    const withPreview: ConvertResponse = {
      ...result,
      source: { ...result.source, preview_url: 'https://preview/x.m4a' }
    };
    let play: ReturnType<typeof mockPlayback>['play'];
    let pause: ReturnType<typeof mockPlayback>['pause'];

    beforeEach(() => {
      ({ play, pause } = mockPlayback());
    });
    afterEach(() => vi.restoreAllMocks());

    it('has no play button without a preview', () => {
      const { queryByRole } = render(ResultHero, { props: { result } });
      expect(queryByRole('button', { name: /Hörprobe/ })).toBeNull();
    });

    it('plays and stops the preview', async () => {
      const { getByRole } = render(ResultHero, { props: { result: withPreview } });
      await fireEvent.click(getByRole('button', { name: 'Hörprobe abspielen' }));
      expect(play).toHaveBeenCalledOnce();
      await fireEvent.click(getByRole('button', { name: 'Hörprobe stoppen' }));
      expect(pause).toHaveBeenCalledOnce();
      expect(getByRole('button', { name: 'Hörprobe abspielen' })).toBeInTheDocument();
    });

    it('follows the browser when a media key pauses and resumes the preview', async () => {
      const { container, getByRole } = render(ResultHero, { props: { result: withPreview } });
      const audio = container.querySelector('audio')!;
      await fireEvent.click(getByRole('button', { name: 'Hörprobe abspielen' }));
      await fireEvent.pause(audio);
      expect(getByRole('button', { name: 'Hörprobe abspielen' })).toBeInTheDocument();
      await fireEvent.play(audio);
      expect(getByRole('button', { name: 'Hörprobe stoppen' })).toBeInTheDocument();
    });

    it('stays playable when it is stopped before the audio has loaded', async () => {
      const { getByRole } = render(ResultHero, { props: { result: withPreview } });
      let interrupt!: (reason: DOMException) => void;
      play.mockImplementation(function (this: HTMLMediaElement) {
        this.dispatchEvent(new Event('play'));
        return new Promise((_resolve, reject) => (interrupt = reject));
      });
      await fireEvent.click(getByRole('button', { name: 'Hörprobe abspielen' }));
      await fireEvent.click(getByRole('button', { name: 'Hörprobe stoppen' }));
      interrupt(new DOMException('interrupted by a call to pause()', 'AbortError'));
      await new Promise((resolve) => setTimeout(resolve));
      expect(getByRole('button', { name: 'Hörprobe abspielen' })).toBeInTheDocument();
    });

    it('removes the button when the audio cannot be loaded', async () => {
      const { container, queryByRole } = render(ResultHero, { props: { result: withPreview } });
      await fireEvent.error(container.querySelector('audio')!);
      expect(queryByRole('button', { name: /Hörprobe/ })).toBeNull();
    });
  });

  describe('cover colour', () => {
    const withCover: ConvertResponse = {
      ...result,
      source: { ...result.source, artwork: 'https://covers/x.jpg' }
    };
    const tint = () => document.documentElement.style.getPropertyValue('--tint');
    afterEach(() => {
      vi.restoreAllMocks();
      document.documentElement.style.removeProperty('--tint');
    });

    it('tints the page with the colour of the cover', async () => {
      vi.spyOn(coverColor, 'loadCoverHue').mockResolvedValue({ h: 200, s: 0.6 });
      render(ResultHero, { props: { result: withCover } });
      await waitFor(() => expect(tint()).toMatch(/^hsl\(200/));
    });

    it('keeps the normal accent when the cover gives no colour', async () => {
      const load = vi.spyOn(coverColor, 'loadCoverHue').mockResolvedValue(null);
      render(ResultHero, { props: { result: withCover } });
      await waitFor(() => expect(load).toHaveBeenCalledWith('https://covers/x.jpg'));
      expect(tint()).toBe('');
    });

    it('gives the accent back when the result goes away', async () => {
      vi.spyOn(coverColor, 'loadCoverHue').mockResolvedValue({ h: 200, s: 0.6 });
      const { unmount } = render(ResultHero, { props: { result: withCover } });
      await waitFor(() => expect(tint()).not.toBe(''));
      unmount();
      expect(tint()).toBe('');
    });

    it('keeps the tint while services answer', async () => {
      const load = vi.spyOn(coverColor, 'loadCoverHue').mockResolvedValue({ h: 200, s: 0.6 });
      const { rerender } = render(ResultHero, { props: { result: withCover } });
      await waitFor(() => expect(tint()).not.toBe(''));
      const before = tint();
      await rerender({
        result: {
          ...withCover,
          source: { ...withCover.source },
          targets: { ...withCover.targets, deezer: { status: 'ok', url: 'https://deezer/track/3' } }
        }
      });
      expect(tint()).toBe(before);
      expect(load).toHaveBeenCalledOnce();
    });
  });

  describe('record', () => {
    const track: ConvertResponse = {
      ...result,
      source: { ...result.source, artwork: 'https://covers/x.jpg', preview_url: 'https://preview/x.m4a' }
    };

    beforeEach(() => {
      vi.spyOn(coverColor, 'loadCoverHue').mockResolvedValue(null);
      mockPlayback();
    });
    afterEach(() => vi.restoreAllMocks());

    it('sits behind the cover of a track and spins while the preview plays', async () => {
      const { container, getByRole } = render(ResultHero, { props: { result: track } });
      const record = container.querySelector('.record')!;
      expect(record).not.toBeNull();
      expect(record).not.toHaveClass('spinning');
      await fireEvent.click(getByRole('button', { name: 'Hörprobe abspielen' }));
      expect(record).toHaveClass('spinning');
    });

    it('stops spinning when the audio fails while playing', async () => {
      const { container, getByRole } = render(ResultHero, { props: { result: track } });
      await fireEvent.click(getByRole('button', { name: 'Hörprobe abspielen' }));
      await fireEvent.error(container.querySelector('audio')!);
      expect(container.querySelector('.record')).not.toHaveClass('spinning');
    });

    it('stops spinning when the browser pauses the preview', async () => {
      const { container, getByRole } = render(ResultHero, { props: { result: track } });
      await fireEvent.click(getByRole('button', { name: 'Hörprobe abspielen' }));
      await fireEvent.pause(container.querySelector('audio')!);
      expect(container.querySelector('.record')).not.toHaveClass('spinning');
    });

    it('stops spinning when the browser refuses to play', async () => {
      const { container, getByRole } = render(ResultHero, { props: { result: track } });
      vi.mocked(HTMLMediaElement.prototype.play).mockImplementation(async function (
        this: HTMLMediaElement
      ) {
        this.dispatchEvent(new Event('play'));
        throw new DOMException('no supported source', 'NotSupportedError');
      });
      await fireEvent.click(getByRole('button', { name: 'Hörprobe abspielen' }));
      await waitFor(() => expect(container.querySelector('button.cover')).toBeNull());
      expect(container.querySelector('.record')).not.toHaveClass('spinning');
    });

    it('is left out for an artist', () => {
      const artist: ConvertResponse = { ...track, source: { ...track.source, type: 'artist' } };
      const { container } = render(ResultHero, { props: { result: artist } });
      expect(container.querySelector('.record')).toBeNull();
    });

    it('is left out without a cover', () => {
      const { container } = render(ResultHero, { props: { result } });
      expect(container.querySelector('.record')).toBeNull();
    });

    it('keeps no room for a record that is not there', () => {
      const artist: ConvertResponse = { ...track, source: { ...track.source, type: 'artist' } };
      const bare = (props: ConvertResponse) =>
        render(ResultHero, { props: { result: props } })
          .container.querySelector('.hero')!
          .classList.contains('bare');
      expect(bare(track)).toBe(false);
      expect(bare(artist)).toBe(true);
      expect(bare(result)).toBe(true);
    });
  });

  describe('album of a track', () => {
    it('links to the conversion of the album', () => {
      const track: ConvertResponse = {
        ...result,
        source: { ...result.source, album: 'OutRun', album_url: 'https://deezer/album/7?x=1' }
      };
      const { getByRole, getByText } = render(ResultHero, { props: { result: track } });
      expect(getByText('auf')).toBeInTheDocument();
      expect(getByRole('link', { name: 'OutRun' })).toHaveAttribute(
        'href',
        '/?url=https%3A%2F%2Fdeezer%2Falbum%2F7%3Fx%3D1'
      );
    });

    it('prints the album name without a link when the source gave none', () => {
      const track: ConvertResponse = { ...result, source: { ...result.source, album: 'OutRun' } };
      const { getByText, queryByRole } = render(ResultHero, { props: { result: track } });
      expect(getByText('OutRun')).toBeInTheDocument();
      expect(queryByRole('link', { name: 'OutRun' })).toBeNull();
    });
  });
});
