from __future__ import annotations

import re
import unicodedata
from difflib import SequenceMatcher
from typing import Literal

from linkhop.models.domain import MatchType, ResolvedContent

ThresholdStatus = Literal["ok", "ok_low", "not_found"]

_PUNCT_RE = re.compile(r"[^\w\s]", flags=re.UNICODE)
_WS_RE = re.compile(r"\s+")
_BRACKET_RE = re.compile(r"\s*[\(\[]([^\(\)\[\]]+)[\)\]]")
_DASH_SUFFIX_RE = re.compile(r"\s+[-\u2013\u2014]\s+(.+)$")
_INLINE_FEAT_RE = re.compile(r"\s+(?:feat\.?|ft\.?|featuring)\s+(.+)$", flags=re.IGNORECASE)

# Connector tokens that join collaborating artists into one string on some services
# (Deezer tends to return "A feat. B" as a single artist name, Spotify splits them).
# Stripping these makes the two shapes comparable.
_ARTIST_STOPWORDS = frozenset({"feat", "ft", "featuring", "with", "and"})

_QUALIFIER_PATTERNS: tuple[tuple[str, re.Pattern[str]], ...] = (
    ("live", re.compile(r"\blive\b")),
    ("acoustic", re.compile(r"\b(?:acoustic|unplugged)\b")),
    ("remix", re.compile(r"\b(?:remix|(?:radio|club|extended|dub|vip|bootleg)\s+mix)\b")),
    ("instrumental", re.compile(r"\binstrumental\b")),
    ("karaoke", re.compile(r"\b(?:karaoke|tribute)\b")),
    ("sped_up", re.compile(r"\b(?:sped\s+up|speed\s+up|nightcore)\b")),
    ("slowed", re.compile(r"\bslowed\b")),
    ("demo", re.compile(r"\bdemo\b")),
    ("acapella", re.compile(r"\b(?:a\s+capp?ella|acapp?ella)\b")),
)
_FEAT_PREFIX_RE = re.compile(r"^(?:feat|ft|featuring|with)\s+(.+)$")
_REMASTER_RE = re.compile(r"\bremaster(?:ed)?\b")
_QUALIFIER_MISMATCH_PENALTY = 0.25


def _normalize(s: str) -> str:
    s = unicodedata.normalize("NFKD", s)
    s = "".join(c for c in s if not unicodedata.combining(c))
    s = _PUNCT_RE.sub(" ", s)
    s = _WS_RE.sub(" ", s).strip().lower()
    return s


def _classify_segment(segment: str) -> tuple[bool, set[str], set[str]]:
    norm = _normalize(segment)
    if not norm:
        return False, set(), set()

    qualifiers = {name for name, pat in _QUALIFIER_PATTERNS if pat.search(norm)}
    if qualifiers:
        return True, qualifiers, set()

    feat_match = _FEAT_PREFIX_RE.match(norm)
    if feat_match:
        tokens = {t for t in feat_match.group(1).split() if t and t not in _ARTIST_STOPWORDS}
        return True, set(), tokens

    if _REMASTER_RE.search(norm):
        return True, set(), set()

    return False, set(), set()


def _parse_title(raw: str) -> tuple[str, frozenset[str], set[str]]:
    qualifiers: set[str] = set()
    feat_tokens: set[str] = set()

    def _replace_bracket(match: re.Match[str]) -> str:
        strip, seg_quals, seg_feat = _classify_segment(match.group(1))
        if not strip:
            return match.group(0)
        qualifiers.update(seg_quals)
        feat_tokens.update(seg_feat)
        return " "

    cleaned = _BRACKET_RE.sub(_replace_bracket, raw)

    while True:
        dash = _DASH_SUFFIX_RE.search(cleaned)
        if not dash:
            break
        strip, seg_quals, seg_feat = _classify_segment(dash.group(1))
        if not strip:
            break
        qualifiers.update(seg_quals)
        feat_tokens.update(seg_feat)
        cleaned = cleaned[: dash.start()]

    inline_feat = _INLINE_FEAT_RE.search(cleaned)
    if inline_feat and _normalize(cleaned[: inline_feat.start()]):
        feat_tokens.update(
            t for t in _normalize(inline_feat.group(1)).split() if t and t not in _ARTIST_STOPWORDS
        )
        cleaned = cleaned[: inline_feat.start()]

    base = _normalize(cleaned)
    if not base:
        return _normalize(raw), frozenset(), set()
    return base, frozenset(qualifiers), feat_tokens


def _artist_tokens(names: tuple[str, ...]) -> set[str]:
    out: set[str] = set()
    for name in names:
        for tok in _normalize(name).split():
            if tok and tok not in _ARTIST_STOPWORDS:
                out.add(tok)
    return out


def _token_jaccard(ta: set[str], tb: set[str]) -> float:
    if not ta or not tb:
        return 0.0
    return len(ta & tb) / len(ta | tb)


def title_similarity(a: str, b: str) -> float:
    base_a, qual_a, _ = _parse_title(a)
    base_b, qual_b, _ = _parse_title(b)
    if not base_a or not base_b:
        return 0.0
    sim = SequenceMatcher(None, base_a, base_b).ratio()
    if qual_a != qual_b:
        sim *= 0.7
    return sim


def artist_overlap(a: tuple[str, ...], b: tuple[str, ...]) -> float:
    return _token_jaccard(_artist_tokens(a), _artist_tokens(b))


def duration_score(a_ms: int | None, b_ms: int | None) -> float:
    if a_ms is None or b_ms is None:
        return 0.5  # neutral when either side lacks a duration
    diff_s = abs(a_ms - b_ms) / 1000
    return max(0.0, 1.0 - diff_s / 10.0)


def score_candidate(
    source: ResolvedContent, candidate: ResolvedContent, match: MatchType
) -> float:
    if match in {"isrc", "upc"}:
        return 1.0
    base_a, qual_a, feat_a = _parse_title(source.title)
    base_b, qual_b, feat_b = _parse_title(candidate.title)
    if not base_a or not base_b:
        title = 0.0
    else:
        title = SequenceMatcher(None, base_a, base_b).ratio()
        if qual_a != qual_b:
            title *= 0.7

    ta = _artist_tokens(source.artists)
    tb = _artist_tokens(candidate.artists)
    artists = max(_token_jaccard(ta, tb), _token_jaccard(ta | feat_a, tb | feat_b))

    # Album and artist content have no duration on either side; duration_score would
    # contribute a constant 0.5, capping a perfect match at 0.9. Re-distribute its
    # weight across title and artists when duration is unavailable on either side.
    if source.duration_ms is None or candidate.duration_ms is None:
        score = title * 0.5 + artists * 0.5
    else:
        dur = duration_score(source.duration_ms, candidate.duration_ms)
        score = title * 0.4 + artists * 0.4 + dur * 0.2

    if qual_a != qual_b:
        score = max(0.0, score - _QUALIFIER_MISMATCH_PENALTY)
    return round(score, 3)


def threshold_status(confidence: float) -> ThresholdStatus:
    """Bucket a confidence score into a canonical status label.

    - 'ok' for confidence >= 0.7 (auto-accept).
    - 'ok_low' for 0.4 <= confidence < 0.7 (UI shows a "~match" badge).
    - 'not_found' for < 0.4 (no candidate surfaced).
    """
    if confidence >= 0.7:
        return "ok"
    if confidence >= 0.4:
        return "ok_low"
    return "not_found"
