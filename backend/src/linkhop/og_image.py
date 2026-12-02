from __future__ import annotations

import struct
import zlib

_WIDTH = 1200
_HEIGHT = 630

# Catppuccin Mocha palette (RGB)
_CRUST = (17, 17, 27)
_BASE = (30, 30, 46)
_SURFACE0 = (49, 50, 68)
_TEXT = (205, 214, 244)
_SUBTEXT = (166, 173, 200)
_TEAL = (148, 226, 213)

# Compact 5x7 uppercase/ASCII bitmap glyphs (each row is a 5-bit mask).
_FONT: dict[str, tuple[int, ...]] = {
    " ": (0, 0, 0, 0, 0, 0, 0),
    "!": (4, 4, 4, 4, 4, 0, 4),
    "&": (12, 18, 20, 8, 21, 18, 13),
    "'": (4, 4, 0, 0, 0, 0, 0),
    "(": (2, 4, 8, 8, 8, 4, 2),
    ")": (8, 4, 2, 2, 2, 4, 8),
    ",": (0, 0, 0, 0, 4, 4, 8),
    "-": (0, 0, 0, 14, 0, 0, 0),
    ".": (0, 0, 0, 0, 0, 12, 12),
    "/": (1, 2, 2, 4, 8, 8, 16),
    ":": (0, 4, 0, 0, 0, 4, 0),
    "?": (14, 17, 2, 4, 4, 0, 4),
    "0": (14, 17, 19, 21, 25, 17, 14),
    "1": (4, 12, 4, 4, 4, 4, 14),
    "2": (14, 17, 1, 6, 8, 16, 31),
    "3": (14, 17, 1, 6, 1, 17, 14),
    "4": (2, 6, 10, 18, 31, 2, 2),
    "5": (31, 16, 30, 1, 1, 17, 14),
    "6": (6, 8, 16, 30, 17, 17, 14),
    "7": (31, 1, 2, 4, 8, 8, 8),
    "8": (14, 17, 17, 14, 17, 17, 14),
    "9": (14, 17, 17, 15, 1, 2, 12),
    "A": (14, 17, 17, 31, 17, 17, 17),
    "B": (30, 17, 17, 30, 17, 17, 30),
    "C": (14, 17, 16, 16, 16, 17, 14),
    "D": (28, 18, 17, 17, 17, 18, 28),
    "E": (31, 16, 16, 30, 16, 16, 31),
    "F": (31, 16, 16, 30, 16, 16, 16),
    "G": (14, 17, 16, 23, 17, 17, 15),
    "H": (17, 17, 17, 31, 17, 17, 17),
    "I": (14, 4, 4, 4, 4, 4, 14),
    "J": (7, 2, 2, 2, 18, 18, 12),
    "K": (17, 18, 20, 24, 20, 18, 17),
    "L": (16, 16, 16, 16, 16, 16, 31),
    "M": (17, 27, 21, 21, 17, 17, 17),
    "N": (17, 25, 21, 19, 17, 17, 17),
    "O": (14, 17, 17, 17, 17, 17, 14),
    "P": (30, 17, 17, 30, 16, 16, 16),
    "Q": (14, 17, 17, 17, 21, 18, 13),
    "R": (30, 17, 17, 30, 20, 18, 17),
    "S": (15, 16, 16, 14, 1, 1, 30),
    "T": (31, 4, 4, 4, 4, 4, 4),
    "U": (17, 17, 17, 17, 17, 17, 14),
    "V": (17, 17, 17, 17, 17, 10, 4),
    "W": (17, 17, 17, 21, 21, 27, 17),
    "X": (17, 17, 10, 4, 10, 17, 17),
    "Y": (17, 17, 10, 4, 4, 4, 4),
    "Z": (31, 1, 2, 4, 8, 16, 31),
}


def _png_chunk(tag: bytes, data: bytes) -> bytes:
    return (
        struct.pack(">I", len(data))
        + tag
        + data
        + struct.pack(">I", zlib.crc32(tag + data) & 0xFFFFFFFF)
    )


def _fill_rect(
    buf: bytearray, x0: int, y0: int, x1: int, y1: int, color: tuple[int, int, int]
) -> None:
    x0 = max(0, min(_WIDTH, x0))
    x1 = max(0, min(_WIDTH, x1))
    y0 = max(0, min(_HEIGHT, y0))
    y1 = max(0, min(_HEIGHT, y1))
    if x0 >= x1 or y0 >= y1:
        return
    row_bytes = bytes(color) * (x1 - x0)
    for y in range(y0, y1):
        start = (y * _WIDTH + x0) * 3
        buf[start : start + len(row_bytes)] = row_bytes


def _draw_text(
    buf: bytearray,
    text: str,
    x: int,
    y: int,
    scale: int,
    color: tuple[int, int, int],
    max_width: int,
) -> int:
    cx = x
    step = 6 * scale
    for ch in text.upper():
        if cx + 5 * scale > x + max_width:
            break
        glyph = _FONT.get(ch, _FONT[" "])
        for row_idx, mask in enumerate(glyph):
            if not mask:
                continue
            py = y + row_idx * scale
            for col in range(5):
                if mask & (1 << (4 - col)):
                    px = cx + col * scale
                    _fill_rect(buf, px, py, px + scale, py + scale, color)
        cx += step
    return cx - x


def render_og_card(title: str, subtitle: str, services: list[str]) -> bytes:
    """Render a 1200x630 RGB PNG OpenGraph card."""
    buf = bytearray(bytes(_CRUST) * (_WIDTH * _HEIGHT))

    # Card surface and teal left accent strip.
    _fill_rect(buf, 56, 56, _WIDTH - 56, _HEIGHT - 56, _BASE)
    _fill_rect(buf, 56, 56, 72, _HEIGHT - 56, _TEAL)

    # Brand header.
    _draw_text(buf, "LINKHOP.", 116, 108, 4, _TEAL, 400)

    # Title and artist subtitle.
    clean_title = title.strip()[:38]
    _draw_text(buf, clean_title, 116, 210, 6, _TEXT, _WIDTH - 220)
    if subtitle.strip():
        _draw_text(buf, subtitle.strip()[:48], 116, 290, 4, _SUBTEXT, _WIDTH - 220)

    # Service badges along the bottom of the card.
    px = 116
    py = 450
    for svc in services[:5]:
        label = svc.strip()[:14]
        if not label:
            continue
        pill_w = len(label) * 18 + 36
        if px + pill_w > _WIDTH - 100:
            break
        _fill_rect(buf, px, py, px + pill_w, py + 52, _SURFACE0)
        _draw_text(buf, label, px + 18, py + 15, 3, _TEXT, pill_w - 24)
        px += pill_w + 18

    raw = bytearray()
    stride = _WIDTH * 3
    for y in range(_HEIGHT):
        raw.append(0)
        start = y * stride
        raw.extend(buf[start : start + stride])

    ihdr = struct.pack(">IIBBBBB", _WIDTH, _HEIGHT, 8, 2, 0, 0, 0)
    return (
        b"\x89PNG\r\n\x1a\n"
        + _png_chunk(b"IHDR", ihdr)
        + _png_chunk(b"IDAT", zlib.compress(bytes(raw), level=6))
        + _png_chunk(b"IEND", b"")
    )
