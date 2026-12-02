const LINK = /^(https?:\/\/|spotify:)\S+$/;
const ISRC = /^(?:isrc:)?[A-Z]{2}-?[A-Z0-9]{3}-?\d{2}-?\d{5}$/i;
const UPC = /^(?:upc:|ean:)?\d{12,13}$/i;
const TOKEN_RE =
  /(?:https?:\/\/\S+|spotify:[a-z]+:[A-Za-z0-9]+|\b(?:isrc:)?[A-Z]{2}-?[A-Z0-9]{3}-?\d{2}-?\d{5}\b|\b(?:upc:|ean:)?\d{12,13}\b)/gi;
const TRAILING_PUNCT = /[>).,!?'"\];:]+$/;

const PLAYLIST_PATTERNS = [
  /^https?:\/\/(?:open\.)?spotify\.com\/(?:intl-[A-Za-z-]+\/)?playlist\/[A-Za-z0-9]+/i,
  /^spotify:playlist:[A-Za-z0-9]+$/i,
  /^https?:\/\/(?:www\.)?deezer\.com\/(?:[a-z]{2}\/)?playlist\/\d+/i,
  /^https?:\/\/(?:www\.|listen\.)?tidal\.com\/(?:browse\/)?playlist\/[0-9a-f-]+/i,
  /^https?:\/\/(?:music\.|www\.|m\.)?youtube\.com\/playlist\?.*list=(?!OLAK5uy_)[A-Za-z0-9_-]{2,}/i
];

export function isLink(text: string): boolean {
  const trimmed = text.trim();
  return LINK.test(trimmed) || ISRC.test(trimmed) || UPC.test(trimmed);
}

export function isPlaylistUrl(text: string): boolean {
  const trimmed = text.trim();
  return PLAYLIST_PATTERNS.some((re) => re.test(trimmed));
}

export function extractLinks(text: string): string[] {
  const seen = new Set<string>();
  const out: string[] = [];
  for (const match of text.matchAll(TOKEN_RE)) {
    const cleaned = match[0].replace(TRAILING_PUNCT, '');
    if (!cleaned || seen.has(cleaned)) continue;
    if (isLink(cleaned)) {
      seen.add(cleaned);
      out.push(cleaned);
    }
  }
  return out;
}
