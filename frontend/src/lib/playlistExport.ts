import type { PlaylistResponse, PlaylistTrackResult } from '#lib/api/types.ts';

function trackUrlFor(item: PlaylistTrackResult, service: string): string | null {
  if (!item.result) return item.url || null;
  if (item.result.source.service === service) return item.result.source.url;
  const target = item.result.targets[service];
  if (target && (target.status === 'ok' || target.status === 'ok_low') && target.url) {
    return target.url;
  }
  return item.result.source.url || item.url || null;
}

export function toM3u(data: PlaylistResponse, service: string): string {
  const lines = ['#EXTM3U', `#PLAYLIST:${data.playlist.title}`];
  for (const item of data.tracks) {
    const secs = item.duration_ms ? Math.round(item.duration_ms / 1000) : -1;
    const artist = item.artists.join(', ');
    const label = artist ? `${artist} - ${item.title}` : item.title;
    const url = trackUrlFor(item, service);
    if (!url) continue;
    lines.push(`#EXTINF:${secs},${label}`);
    lines.push(url);
  }
  return lines.join('\n') + '\n';
}

function csvCell(value: string): string {
  if (/[",\n\r]/.test(value)) return `"${value.replace(/"/g, '""')}"`;
  return value;
}

export function toCsv(data: PlaylistResponse, serviceIds: string[]): string {
  const header = ['index', 'title', 'artists', 'album', 'source_url', ...serviceIds];
  const rows = [header.map(csvCell).join(',')];
  for (const item of data.tracks) {
    const urls = serviceIds.map((sid) => {
      if (!item.result) return '';
      if (item.result.source.service === sid) return item.result.source.url;
      const t = item.result.targets[sid];
      return t && (t.status === 'ok' || t.status === 'ok_low') && t.url ? t.url : '';
    });
    rows.push(
      [
        String(item.index + 1),
        item.title,
        item.artists.join('; '),
        item.album ?? '',
        item.url,
        ...urls
      ]
        .map(csvCell)
        .join(',')
    );
  }
  return rows.join('\n') + '\n';
}

export function toJson(data: PlaylistResponse): string {
  return JSON.stringify(data, null, 2) + '\n';
}

export function downloadText(filename: string, content: string, mime: string): void {
  const blob = new Blob([content], { type: mime });
  const href = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = href;
  a.download = filename;
  a.click();
  setTimeout(() => URL.revokeObjectURL(href), 1000);
}
