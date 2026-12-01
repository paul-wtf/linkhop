const LINK = /^(https?:\/\/|spotify:)\S+$/;
const ISRC = /^(?:isrc:)?[A-Z]{2}-?[A-Z0-9]{3}-?\d{2}-?\d{5}$/i;
const UPC = /^(?:upc:|ean:)?\d{12,13}$/i;

export function isLink(text: string): boolean {
  const trimmed = text.trim();
  return LINK.test(trimmed) || ISRC.test(trimmed) || UPC.test(trimmed);
}
