import type { Page } from '@playwright/test';
import type {
  BatchConvertResponse,
  ConvertResponse,
  PlaylistResponse,
  SearchResponse,
  ServicesResponse
} from '#lib/api/types.ts';
import type { HistoryEntry } from '#lib/stores/history.ts';

export const PHONE = { width: 390, height: 844 };
export const DESKTOP = { width: 1280, height: 800 };

export const COVER = `data:image/svg+xml,${encodeURIComponent(
  '<svg xmlns="http://www.w3.org/2000/svg" width="100" height="100"><rect width="100" height="100" fill="#e9925c"/></svg>'
)}`;

export const SERVICES: ServicesResponse = {
  services: [
    { id: 'spotify', name: 'Spotify', capabilities: ['track', 'album', 'artist'] },
    { id: 'tidal', name: 'Tidal', capabilities: ['track', 'album', 'artist'] },
    { id: 'deezer', name: 'Deezer', capabilities: ['track', 'album', 'artist'] },
    { id: 'apple_music', name: 'Apple Music', capabilities: ['track', 'album', 'artist'] },
    { id: 'youtube_music', name: 'YouTube Music', capabilities: ['track', 'album', 'artist'] },
    { id: 'soundcloud', name: 'SoundCloud', capabilities: ['track'] },
    { id: 'bandcamp', name: 'Bandcamp', capabilities: ['track', 'album', 'artist'] },
    { id: 'qobuz', name: 'Qobuz', capabilities: ['track', 'album', 'artist'] }
  ]
};

const TARGETS: ConvertResponse['targets'] = {
  tidal: { status: 'ok', url: 'https://tidal.com/browse/track/402817365' },
  deezer: { status: 'ok', url: 'https://www.deezer.com/track/3157208841' },
  apple_music: { status: 'ok', url: 'https://music.apple.com/us/album/1790024417?i=1790024423' },
  youtube_music: { status: 'ok', url: 'https://music.youtube.com/watch?v=b7Kq2mXw9Zs' },
  soundcloud: {
    status: 'ok_low',
    url: 'https://soundcloud.com/pale-arcade/night-bus-61-live',
    title: 'Night Bus 61 (Live)',
    artists: ['Pale Arcade'],
    confidence: 0.71,
    alternatives: ['Demo', 'Remix', 'Edit'].map((version, i) => ({
      status: 'ok_low',
      url: `https://soundcloud.com/pale-arcade/night-bus-61-${version.toLowerCase()}`,
      title: `Night Bus 61 (${version})`,
      artists: ['Pale Arcade'],
      confidence: 0.6 - i / 10
    }))
  },
  qobuz: { status: 'not_found' },
  bandcamp: { status: 'error', message: 'search returned non-JSON' }
};

export function result(
  overrides: Partial<ConvertResponse['source']> = {},
  targets: ConvertResponse['targets'] = TARGETS
): ConvertResponse {
  return {
    source: {
      service: 'spotify',
      type: 'track',
      id: '5Qn8cTz1VbRkq0aLm3XeWd',
      url: 'https://open.spotify.com/track/5Qn8cTz1VbRkq0aLm3XeWd',
      title: 'Night Bus 61',
      artists: ['Pale Arcade'],
      album: 'Last Stop First',
      album_url: 'https://open.spotify.com/album/2hVn6RkYw0sJq8TzLb4GdE',
      artwork: COVER,
      preview_url: 'https://preview.invalid/night-bus-61.mp3',
      isrc: 'GBK3W2600417',
      upc: '0602465091174',
      ...overrides
    },
    targets,
    cache: { hit: false, ttl_seconds: 3600 }
  };
}

const event = (name: string, data: unknown) => `event: ${name}\ndata: ${JSON.stringify(data)}\n\n`;

function streamParts(response: ConvertResponse) {
  const targets = Object.entries(response.targets);
  return {
    source: event('source', {
      source: response.source,
      pending: targets.map(([service]) => service)
    }),
    targets: targets
      .map(([service, target]) => event('target', { service, result: target }))
      .join(''),
    done: event('done', response)
  };
}

const stream = (response: ConvertResponse) => Object.values(streamParts(response)).join('');

function playlistStream({ playlist, tracks }: PlaylistResponse): string {
  return [
    event('meta', playlist),
    ...tracks.map((item) => event('track', { index: item.index, total: tracks.length, item })),
    event('done', { playlist, tracks })
  ].join('');
}

export async function mockApi(
  page: Page,
  opts: {
    convert?: ConvertResponse;
    search?: SearchResponse;
    batch?: BatchConvertResponse;
    playlist?: PlaylistResponse;
    convertError?: { status: number; message: string };
  } = {}
): Promise<void> {
  const error = (code: string, message = `mocked ${code}`) => ({ error: { code, message } });

  await page.route(
    (url) => url.pathname.startsWith('/api/'),
    (route) => {
      const path = new URL(route.request().url()).pathname;
      if (path.startsWith('/api/v1/c/')) return route.fulfill({ json: opts.convert ?? result() });
      switch (path) {
        case '/api/v1/services':
          return route.fulfill({ json: SERVICES });
        case '/api/v1/search':
          return route.fulfill({ json: opts.search ?? { results: [] } });
        case '/api/v1/convert':
          return route.fulfill({
            json: {
              ...(opts.convert ?? result()),
              share: { id: 'abc123', url: 'https://linkhop.example/c/abc123' }
            }
          });
        case '/api/v1/convert/stream':
          return opts.convertError
            ? route.fulfill({
                status: opts.convertError.status,
                json: error('convert_failed', opts.convertError.message)
              })
            : route.fulfill({
                contentType: 'text/event-stream',
                body: stream(opts.convert ?? result())
              });
        case '/api/v1/convert/batch':
          return route.fulfill({ json: opts.batch ?? { items: [], truncated: false } });
        case '/api/v1/playlist/stream':
          return opts.playlist
            ? route.fulfill({
                contentType: 'text/event-stream',
                body: playlistStream(opts.playlist)
              })
            : route.fulfill({ status: 501, json: error('not_mocked') });
        default:
          return route.fulfill({ status: 501, json: error('not_mocked') });
      }
    }
  );
}

declare global {
  interface Window {
    heldConversion: { send: (events: string) => void; aborted: () => boolean };
  }
}

// In the page, because route.fulfill can only answer with a whole body.
export async function holdConversion(page: Page, response: ConvertResponse = result()) {
  await page.addInitScript(() => {
    const { fetch } = window;
    window.fetch = (input, init) => {
      if (!String(input).includes('/api/v1/convert/stream')) return fetch(input, init);
      const signal = init!.signal!;
      const body = new ReadableStream<Uint8Array>({
        start(controller) {
          signal.addEventListener('abort', () => controller.error(signal.reason));
          window.heldConversion = {
            send: (events) => controller.enqueue(new TextEncoder().encode(events)),
            aborted: () => signal.aborted
          };
        }
      });
      return Promise.resolve(new Response(body));
    };
  });
  const parts = streamParts(response);
  return {
    async send(part: keyof typeof parts) {
      await page.waitForFunction(() => window.heldConversion);
      await page.evaluate((events) => window.heldConversion.send(events), parts[part]);
    },
    aborted: () => page.evaluate(() => window.heldConversion.aborted())
  };
}

export async function seed(
  page: Page,
  opts: { theme: 'dark' | 'light'; preferred?: string; history?: HistoryEntry[] }
): Promise<void> {
  await page.addInitScript(({ theme, preferred, history }) => {
    localStorage.setItem('linkhop:theme', theme);
    if (preferred) localStorage.setItem('linkhop:preferred', preferred);
    if (history) localStorage.setItem('linkhop:history', JSON.stringify(history));
  }, opts);
}
