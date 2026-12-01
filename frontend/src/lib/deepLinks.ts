import type { ConvertResponse } from '#lib/api/types.ts';

export function toDeepLink(serviceId: string, webUrl: string): string {
  try {
    const parsed = new URL(webUrl);
    if (serviceId === 'spotify') {
      const m = /^\/(?:intl-[a-z-]+\/)?(track|album|artist)\/([A-Za-z0-9]+)/i.exec(parsed.pathname);
      if (m) return `spotify:${m[1]}:${m[2]}`;
    } else if (serviceId === 'tidal') {
      const m = /^\/(?:browse\/)?(track|album|artist)\/(\d+)/i.exec(parsed.pathname);
      if (m) return `tidal://${m[1]}/${m[2]}`;
    } else if (serviceId === 'apple_music') {
      return `music://${parsed.host}${parsed.pathname}${parsed.search}`;
    } else if (serviceId === 'deezer') {
      const m = /^\/(?:[a-z]{2}\/)?(track|album|artist)\/(\d+)/i.exec(parsed.pathname);
      if (m) return `deezer://www.deezer.com/${m[1]}/${m[2]}`;
    }
  } catch {
    return webUrl;
  }
  return webUrl;
}

export function formatLinksText(
  result: ConvertResponse,
  nameOf: (serviceId: string) => string
): string {
  const heading = [result.source.title, result.source.artists.join(', ')].filter(Boolean).join(' — ');
  const lines = [heading, `- ${nameOf(result.source.service)}: ${result.source.url}`];
  for (const [sid, target] of Object.entries(result.targets ?? {})) {
    if ((target.status === 'ok' || target.status === 'ok_low') && target.url) {
      lines.push(`- ${nameOf(sid)}: ${target.url}`);
    }
  }
  return lines.join('\n');
}
